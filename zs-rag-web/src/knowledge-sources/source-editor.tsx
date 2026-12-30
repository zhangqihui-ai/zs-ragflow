import { useEffect, useMemo, useRef, useState, type ChangeEvent, type MouseEvent } from "react";
import { useQueryClient } from "@tanstack/react-query";
import { DynamicForm } from "@/components/dynamic-form";
import { Dialog, DialogContent, DialogTitle, DialogDescription } from "@/components/ui/dialog";
import i18n from "@/locales/config";
import {
  getDataSourceFormBaseFields,
  getDataSourceFieldsWithExtras,
  DataSourceFormDefaultValues,
  mergeDataSourceFormValues,
} from "@/pages/user-setting/data-source/constant";
import { Destination, Associations } from "./dialogs";
import { ancestors, listFiles, FileKeys } from "./files-api";
import { connector, sourceError, type SourceDetail } from "./external-api";

type Target = { id: string; name: string };
type Props = { source: string; title: string; entry?: SourceEntry; close: () => void };
const steps = ["连接配置", "内容范围", "同步设置"];
const resetOptions = { keepValues: true };
function stepFor(name: string) {
  return /^(name|source|id|config\.(credentials\.|wiki_base$|is_cloud$|bucket_name$|bucket_type$|gitlab_url$|imap_host$|imap_port$|url$|method$|auth_|headers$|query_params$|request_body$))/.test(
    name,
  )
    ? 0
    : 1;
}
const minioDefaults: SourceValues = {
  name: "",
  source: "minio",
  config: {
    bucket_name: "",
    prefix: "",
    allow_images: false,
    credentials: {
      endpoint_url: "",
      region: "us-east-1",
      addressing_style: "path",
      aws_access_key_id: "",
      aws_secret_access_key: "",
    },
  },
};
function sourceFields(source: string): SourceField[] {
  if (source === "minio") {
    return [
      { name: "name", label: "连接名称", type: "text", required: true },
      {
        name: "config.credentials.endpoint_url",
        label: "服务地址 (Endpoint URL)",
        type: "text",
        required: true,
        placeholder: "172.16.48.44:31381 或 http://172.16.48.44:31381",
      },
      {
        name: "config.credentials.aws_access_key_id",
        label: "Access Key",
        type: "text",
        required: true,
      },
      {
        name: "config.credentials.aws_secret_access_key",
        label: "Secret Key",
        type: "password",
        required: true,
      },
      {
        name: "config.bucket_name",
        label: "存储桶名称 (Bucket)",
        type: "text",
        required: true,
      },
      {
        name: "config.credentials.addressing_style",
        label: "访问风格",
        type: "select",
        defaultValue: "path",
        options: [
          { label: "Path-style (推荐 MinIO)", value: "path" },
          { label: "Virtual-hosted style", value: "virtual" },
        ],
      },
      {
        name: "config.credentials.region",
        label: "区域 (Region，可选)",
        type: "text",
        defaultValue: "us-east-1",
      },
      {
        name: "config.prefix",
        label: "路径前缀（可选）",
        type: "text",
        placeholder: "留空同步整个桶，例如 docs/",
      },
      { name: "config.allow_images", label: "包含图片", type: "checkbox" },
      { name: "config.size_threshold", label: "单文件大小上限（字节）", type: "number" },
    ];
  }
  const t = i18n.t.bind(i18n);
  const fields = [
    ...getDataSourceFormBaseFields(t),
    ...getDataSourceFieldsWithExtras(t, source),
  ].filter(
    (f) =>
      !f.hidden &&
      f.name &&
      !["config.batch_size", "config.sync_deleted_files", "config.show_advanced"].includes(f.name),
  );
  if (source === "s3") {
    fields.push(
      { name: "config.allow_images", label: "包含图片", type: "checkbox" },
      { name: "config.size_threshold", label: "单文件大小上限（字节）", type: "number" },
    );
  }
  if (source === "imap")
    fields.push({
      name: "config.attachment_size_limit",
      label: "附件大小上限（字节，留空使用服务端上限）",
      type: "number",
    });
  if (source === "rest_api") {
    fields.push(
      {
        name: "config.pagination_config.page_param",
        type: "text",
        label: "页码参数",
        shouldRender: (v) => v.config.pagination_type === "page",
      },
      {
        name: "config.pagination_config.page_size",
        type: "number",
        label: "每页条数",
        shouldRender: (v) => v.config.pagination_type !== "none",
      },
    );
  }
  return fields.map((field) => {
    if (field.name === "config.credentials.endpoint_url") return { ...field, required: true };
    if (source === "rest_api" && field.shouldRender) {
      const condition = field.shouldRender;
      return {
        ...field,
        shouldRender: (v: SourceValues) =>
          condition({ ...v, config: { ...v.config, show_advanced: true } }),
      };
    }
    return field;
  });
}
function normalize(source: string, values: SourceValues) {
  const c = { ...values.config };
  if (
    (source === "github" && !c.include_pull_requests && !c.include_issues) ||
    (source === "gitlab" && !c.include_mrs && !c.include_issues && !c.include_code_files)
  )
    throw Error("请至少选择一种要同步的内容");
  if (
    source === "imap" &&
    c.poll_range != null &&
    (!Number.isInteger(Number(c.poll_range)) ||
      Number(c.poll_range) < 0 ||
      Number(c.poll_range) > 36500)
  )
    throw Error("回溯天数应为 0 至 36500 的整数");
  if (source === "rest_api") {
    for (const key of ["headers", "query_params", "request_body"]) {
      const raw = c[key];
      if (typeof raw !== "string" || !raw.trim()) {
        delete c[key];
        continue;
      }
      if (key !== "request_body" && !raw.trim().startsWith("{")) continue;
      try {
        const obj = JSON.parse(raw);
        if (!obj || typeof obj !== "object" || Array.isArray(obj)) throw Error();
        c[key] = obj;
      } catch {
        throw Error(key + " 需要填写有效的 JSON 对象");
      }
    }
  }
  if (source === "minio" || source === "s3") {
    const creds = c.credentials as Record<string, unknown> | undefined;
    if (creds && typeof creds.endpoint_url === "string") {
      const raw = creds.endpoint_url.trim();
      if (raw && !raw.includes("://")) {
        c.credentials = { ...creds, endpoint_url: "http://" + raw };
      } else if (raw !== creds.endpoint_url) {
        c.credentials = { ...creds, endpoint_url: raw };
      }
    }
  }
  return c;
}

export function SourceEditor({ source, title, entry, close }: Props) {
  const client = useQueryClient();
  const ref = useRef<SourceFormRef>(null);
  const body = useRef<HTMLDivElement>(null);
  const [step, setStep] = useState(0);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [tested, setTested] = useState("");
  const [defaults, setDefaults] = useState<SourceValues>();
  const [path, setPath] = useState<Target[]>([]);
  const [useFolder, setUseFolder] = useState(!entry || !!entry.target_folder_id);
  const [autoFolder, setAutoFolder] = useState(!entry);
  const [draftName, setDraftName] = useState(entry?.name || "");
  const [chosen, setChosen] = useState<Target[]>(
    () => entry?.kb_ids?.map((id) => ({ id, name: entry.kb_names?.[id] || "未命名知识库" })) ?? [],
  );
  const [prune, setPrune] = useState(false);
  const supportsPrune = !["feishu_wiki", "rest_api"].includes(source);
  const [settings, setSettings] = useState({
    refresh_freq: 60,
    timeout_secs: 1740,
    batch_size: 100,
    prune_freq: 1440,
  });
  const fields = useMemo(() => sourceFields(source), [source]);
  const displayed = useMemo(
    () => fields.map((f) => ({ ...f, hidden: stepFor(f.name) !== step })),
    [fields, step],
  );
  const id = entry?.id;
  const folder = entry?.target_folder_id;
  useEffect(() => {
    const controller = new AbortController();
    const { signal } = controller;
    async function load() {
      const detail = id
        ? await connector<SourceDetail>("/" + id, "GET", undefined, signal)
        : undefined;
      const values = mergeDataSourceFormValues(
        source === "minio" ? minioDefaults : DataSourceFormDefaultValues[source],
        detail ? { name: detail.name, config: detail.config } : {},
      );
      if (source === "rest_api")
        for (const key of ["request_body", "headers", "query_params"]) {
          const v = values.config[key];
          if (v && typeof v === "object") values.config[key] = JSON.stringify(v, null, 2);
        }
      const config = values.config;
      setSettings({
        refresh_freq: detail?.refresh_freq ?? 60,
        timeout_secs: detail?.timeout_secs ?? 1740,
        batch_size: Number(config.sync_batch_size || config.batch_size || 100),
        prune_freq: detail?.prune_freq ?? 1440,
      });
      setPrune(config.sync_deleted_files === true);
      setDefaults(values);
      const dirs = folder
        ? await ancestors(folder, signal)
        : [(await listFiles("page=1&page_size=1", signal)).parent_folder];
      if (dirs.length) setPath(dirs.map((d, i) => ({ id: d.id, name: i ? d.name : "全部文件" })));
    }
    load().catch((e) => {
      if (!signal.aborted) setError(sourceError(e));
    });
    return () => controller.abort();
  }, [id, source, folder]);
  useEffect(() => {
    if (!defaults || !tested) return;
    return ref.current?.watchDirty((_, v) => {
      if (typeof v.name === "string") setDraftName(v.name.trim());
      try {
        if (JSON.stringify(normalize(source, ref.current?.getFilteredValues() ?? v)) !== tested)
          setTested("");
      } catch {
        setTested("");
      }
    });
  }, [defaults, source, tested]);
  function go(n: number) {
    const nextName = ref.current?.getFilteredValues()?.name;
    if (typeof nextName === "string") setDraftName(nextName.trim());
    setStep(n);
    setError("");
    body.current?.scrollTo(0, 0);
  }
  function navigate(e: MouseEvent<HTMLButtonElement>) {
    go(Number(e.currentTarget.value));
  }
  function change(e: ChangeEvent<HTMLInputElement>) {
    setSettings({ ...settings, [e.target.name]: Number(e.target.value) });
  }
  function toggleFolder(e: ChangeEvent<HTMLInputElement>) {
    setUseFolder(e.target.checked);
  }
  function toggleAutoFolder(e: ChangeEvent<HTMLInputElement>) {
    setAutoFolder(e.target.checked);
  }
  function togglePrune(e: ChangeEvent<HTMLInputElement>) {
    setPrune(e.target.checked);
  }
  function dismiss() {
    if (!busy) close();
  }
  function preventSubmit() {}
  async function submit(e: MouseEvent<HTMLButtonElement>) {
    const test = e.currentTarget.value === "test";
    const form = ref.current;
    if (!form || busy) return;
    setBusy(true);
    setError("");
    try {
      const v = form.getFilteredValues();
      for (const n of [0, 1]) {
        const names = fields
          .filter(
            (f) =>
              stepFor(f.name) === n &&
              (!test || f.name !== "name") &&
              (!f.shouldRender || f.shouldRender(v)),
          )
          .map((f) => f.name);
        if (!(await form.trigger(names))) {
          go(n);
          throw Error("请检查" + steps[n] + "中的必填项");
        }
      }
      const config = normalize(source, v);
      const snapshot = JSON.stringify(config);
      if (test) {
        setTested("");
        await connector("/" + (id || source) + "/test", "POST", { source, config });
        setTested(snapshot);
        return;
      }
      if (!v.name?.trim()) {
        go(0);
        throw Error("请填写连接名称");
      }
      if (!tested || snapshot !== tested) {
        setTested("");
        throw Error("请先测试当前连接配置和内容范围");
      }
      const useAutoFolder = useFolder && autoFolder && (!id || path.length <= 1);
      const folder_id = useFolder && !useAutoFolder ? path.at(-1)?.id : "";
      if (
        (useFolder && !useAutoFolder && !folder_id) ||
        (!useAutoFolder && !folder_id && !chosen.length)
      )
        throw Error("请选择有效的目录或知识库");
      if (Object.values(settings).some((x) => !Number.isSafeInteger(x) || x < 1))
        throw Error("同步参数需要填写正整数");
      const { batch_size, prune_freq, ...sync } = settings;
      const payload = {
        ...sync,
        name: v.name.trim(),
        source,
        targets: {
          ...(useAutoFolder ? { auto_folder: true } : {}),
          folder_id: folder_id || "",
          kb_ids: chosen.map((x) => x.id),
        },
        config: { ...config, batch_size, ...(supportsPrune ? { sync_deleted_files: prune } : {}) },
        ...(supportsPrune && prune ? { prune_freq } : {}),
      };
      await connector(id ? "/" + id : "", id ? "PATCH" : "POST", {
        ...payload,
        reschedule: entry?.status !== "2",
      });
      void client.invalidateQueries({ queryKey: ["data-source"] });
      void client.invalidateQueries({ queryKey: FileKeys.all });
      close();
    } catch (e) {
      setError(sourceError(e));
    } finally {
      setBusy(false);
    }
  }
  function numberField(key: keyof typeof settings, label: string) {
    return (
      <label>
        {label}
        <input name={key} type="number" min="1" value={settings[key] || ""} onChange={change} />
      </label>
    );
  }
  return (
    <Dialog open onOpenChange={dismiss}>
      <DialogContent className="ks-editor">
        <DialogTitle>
          {id ? "编辑" : "添加"} · {title}
        </DialogTitle>
        <DialogDescription className="sr-only">
          配置连接，确定内容范围并设置同步目标
        </DialogDescription>
        <div className="ks-steps">
          {steps.map((s, i) => (
            <button
              key={s}
              value={i}
              aria-current={i === step ? "step" : undefined}
              disabled={busy}
              onClick={navigate}
            >
              {i + 1}　{s}
            </button>
          ))}
        </div>
        <div ref={body} className="ks-edit-scroll">
          {!defaults && !error && "读取配置中…"}
          <fieldset disabled={busy} hidden={step === 2}>
            {defaults && (
              <DynamicForm.Root
                ref={ref}
                fields={displayed}
                defaultValues={defaults}
                resetOptions={resetOptions}
                onSubmit={preventSubmit}
              />
            )}
          </fieldset>
          {step === 2 && (
            <fieldset disabled={busy} className="ks ks-settings">
              <div className="ks-numbers">
                {numberField("refresh_freq", "同步间隔（分钟）")}
                {numberField("timeout_secs", "超时（秒）")}
                {numberField("batch_size", "批次大小")}
              </div>
              {supportsPrune && (
                <>
                  <label>
                    <input type="checkbox" checked={prune} onChange={togglePrune} />
                    同步删除远端已移除的内容
                  </label>
                  {prune && (
                    <>
                      {numberField("prune_freq", "清理间隔（分钟）")}
                      <small>只清理本连接同步的内容，独立上传的副本保留。</small>
                    </>
                  )}
                </>
              )}
              <label>
                <input type="checkbox" checked={useFolder} onChange={toggleFolder} />
                同步到托管文件目录
              </label>
              {useFolder && (!id || path.length <= 1) && (
                <label>
                  <input type="checkbox" checked={autoFolder} onChange={toggleAutoFolder} />
                  自动在根目录创建专属文件夹（{draftName || "连接名称"}）
                </label>
              )}
              {useFolder && autoFolder && (!id || path.length <= 1) && (
                <small>将自动同步到：全部文件 / {draftName || "连接名称"}</small>
              )}
              {id && useFolder && !autoFolder && path.length === 1 && (
                <small>当前同步目录为根目录，建议勾选自动创建专属文件夹或选择子目录</small>
              )}
              {useFolder &&
                !(autoFolder && (!id || path.length <= 1)) &&
                (path.length ? (
                  <Destination path={path} setPath={setPath} rows={[]} />
                ) : (
                  "正在获取目录…"
                ))}
              <strong>关联知识库（可多选）</strong>

              <Associations chosen={chosen} setChosen={setChosen} sourceTargets replace />
            </fieldset>
          )}
        </div>
        {error && <p role="alert">{error}</p>}
        <div className="ks ks-editor-actions">
          <button data-tested={!!tested} disabled={busy || !defaults} value="test" onClick={submit}>
            {tested ? "✓ 测试通过" : "测试连接"}
          </button>
          {step > 0 && (
            <button value={step - 1} disabled={busy} onClick={navigate}>
              上一步
            </button>
          )}
          {step < 2 ? (
            <button
              className="ks-primary"
              disabled={busy || !defaults}
              value={step + 1}
              onClick={navigate}
            >
              下一步
            </button>
          ) : (
            <button
              className="ks-primary"
              disabled={busy || !defaults}
              value="save"
              onClick={submit}
            >
              {entry?.status === "2" ? "保存并保持停止" : "保存并同步"}
            </button>
          )}
        </div>
      </DialogContent>
    </Dialog>
  );
}
