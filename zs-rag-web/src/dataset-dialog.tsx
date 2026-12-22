import { useEffect, useRef, useState, type FormEvent } from "react";
import {
  createDataset,
  deleteDataset,
  embeddingOptions,
  updateDataset,
  type BuiltinParser,
  type DatasetPermission,
  type DatasetRow,
  type Pipeline,
} from "./datasets-api";
import { FormDialog } from "./form-dialog";
import { api, readSession } from "./session";

export type DatasetAction =
  | { kind: "create" }
  | { kind: "edit"; dataset: DatasetRow; canChangePermission: boolean }
  | { kind: "delete"; dataset: DatasetRow };
export type ParserCatalog = {
  builtins: BuiltinParser[];
  pipelines: Pipeline[];
  unavailable: string[];
};

const parserLabels: Record<string, string> = {
  general: "通用",
  qa: "问答",
  resume: "简历",
  manual: "手册",
  table: "表格",
  paper: "论文",
  book: "书籍",
  laws: "法规",
  presentation: "演示文稿",
  picture: "图片",
  one: "全文",
  audio: "音频",
  email: "邮件",
  tag: "标签",
};

export function parserLabel(parser: BuiltinParser) {
  return parserLabels[parser.id] ? parser.title + " · " + parserLabels[parser.id] : parser.title;
}

export function DatasetDialog({
  action,
  token,
  catalog,
  close,
  finish,
  onError,
  modelsHref,
}: {
  action: DatasetAction;
  token: string;
  catalog: ParserCatalog | null;
  close: () => void;
  finish: (id?: string) => void;
  onError: (error: unknown) => string;
  modelsHref: string;
}) {
  const pending = useRef(false);
  const [departmentsChanged, setDepartmentsChanged] = useState(false);
  const [scope, setScope] = useState(action.kind === "edit" ? action.dataset.permission : "me");
  const [departments, setDepartments] = useState<{ id: string; name: string; mine: boolean }[]>([]);
  useEffect(() => {
    const id = sessionStorage.getItem("ragflow.activeWorkspace");
    if (!id || action.kind === "delete") return;
    const controller = new AbortController();
    api<{ departments: typeof departments }>(
      "/api/v1/tenants/" + encodeURIComponent(id) + "/departments",
      { signal: controller.signal },
      token,
    )
      .then((r) => setDepartments(r.departments.filter((d) => d.mine)))
      .catch(() => {
        if (!controller.signal.aborted) setError("部门列表加载失败，请重试");
      });
    return () => controller.abort();
  }, [token, action.kind]);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [models, setModels] = useState<Awaited<ReturnType<typeof embeddingOptions>> | null>(null);
  const [modelError, setModelError] = useState("");
  const [modelRevision, setModelRevision] = useState(0);
  const [parser, setParser] = useState("builtin:general");

  useEffect(() => {
    if (action.kind !== "create") return;
    const controller = new AbortController();
    embeddingOptions(token, controller.signal)
      .then((options) => {
        if (!controller.signal.aborted) setModels(options);
      })
      .catch((reason) => {
        if (!controller.signal.aborted) setModelError(onError(reason));
      });
    return () => controller.abort();
  }, [action.kind, token, modelRevision, onError]);

  function dismiss() {
    if (pending.current) return;
    close();
  }

  async function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    if (pending.current) return;
    if (readSession() !== token) {
      window.location.reload();
      return;
    }
    const fields = new FormData(event.currentTarget);
    const name = String(fields.get("name") ?? "").trim();
    if (action.kind !== "delete" && !name) {
      setError("请输入知识库名称。");
      return;
    }

    pending.current = true;
    setBusy(true);
    setError("");
    try {
      if (action.kind === "create") {
        const embedding_model = String(fields.get("model") ?? "");
        const permission = scope as DatasetPermission;
        const department_ids = fields.getAll("department_ids").map(String);
        const [kind, id, version] = String(fields.get("parser") ?? "").split(":");
        if (!embedding_model || !id || (kind === "pipeline" && !version)) {
          setError("请选择 Embedding 模型和解析方式。");
          return;
        }
        const created = await createDataset(
          kind === "pipeline"
            ? {
                name,
                embedding_model,
                permission,
                department_ids,
                parse_type: 2,
                pipeline_id: id,
                pipeline_version_id: version,
              }
            : { name, embedding_model, permission, department_ids, parse_type: 1, parser_id: id },
          token,
        );
        if (!created?.id) throw new Error("后端未返回知识库 ID，请刷新列表核对创建结果。");
        finish(created.id);
      } else {
        if (action.kind === "edit") {
          const description = String(fields.get("description") ?? "");
          const permission = fields.get("permission");
          await updateDataset(
            action.dataset.id,
            {
              name,
              description,
              ...(action.canChangePermission &&
              (permission === "me" || permission === "team" || permission === "department") &&
              (permission !== action.dataset.permission ||
                (permission === "department" &&
                  departmentsChanged &&
                  fields.getAll("department_ids").map(String).sort().join() !==
                    [...(action.dataset.department_ids ?? [])].sort().join()))
                ? { permission, department_ids: fields.getAll("department_ids").map(String) }
                : {}),
            },
            token,
          );
        } else {
          await deleteDataset(action.dataset.id, token);
        }
        finish();
      }
    } catch (reason) {
      setError(onError(reason));
    } finally {
      pending.current = false;
      setBusy(false);
    }
  }

  const title = { create: "新建知识库", edit: "修改知识库", delete: "删除知识库" }[action.kind];
  const currentPermission = action.kind === "edit" ? action.dataset.permission : "me";
  const selectedPermission =
    currentPermission === "department" || currentPermission === "me" || currentPermission === "team"
      ? currentPermission
      : "";
  const parserOptions = catalog?.builtins ?? [];
  const pipelineOptions = catalog?.pipelines.filter((pipeline) => pipeline.versions?.length) ?? [];
  const selectedParser =
    parser === "builtin:general" && !parserOptions.some((option) => option.id === "general")
      ? ""
      : parser;
  const canCreate = !!models?.options.length && Boolean(selectedParser);
  return (
    <FormDialog
      title={title}
      submitLabel={action.kind === "delete" ? "确认删除" : "保存"}
      busy={busy}
      submitDisabled={action.kind === "create" && !canCreate}
      danger={action.kind === "delete"}
      error={error}
      onSubmit={submit}
      onDismiss={dismiss}
    >
      {action.kind === "delete" ? (
        <p>确认删除「{action.dataset.name}」？该操作无法撤销。</p>
      ) : (
        <label>
          名称
          <input
            name="name"
            required
            autoFocus
            defaultValue={action.kind === "edit" ? action.dataset.name : ""}
          />
        </label>
      )}
      {action.kind === "edit" && (
        <label>
          描述
          <textarea name="description" rows={3} defaultValue={action.dataset.description ?? ""} />
        </label>
      )}
      {action.kind !== "delete" && (
        <label>
          可见范围
          <select
            name="permission"
            defaultValue={selectedPermission}
            onChange={(event) => setScope(event.currentTarget.value)}
            disabled={action.kind === "edit" && !action.canChangePermission}
          >
            {!selectedPermission && (
              <option value="" disabled>
                沿用当前设置
              </option>
            )}
            <option value="me">个人 · 仅自己可见</option>
            <option value="department" disabled={!departments.length}>
              部门共享 · {departments.length ? "包含下级部门" : "暂无所属部门"}
            </option>
            <option value="team">企业共享 · 企业全员可见</option>
          </select>
        </label>
      )}
      {scope === "department" && action.kind !== "delete" && (
        <label>
          共享部门（可多选，包含下级部门）
          <select
            multiple
            required={currentPermission !== "department" || departmentsChanged}
            onChange={() => setDepartmentsChanged(true)}
            name="department_ids"
            key={departments.length}
            disabled={action.kind === "edit" && !action.canChangePermission}
            defaultValue={action.kind === "edit" ? (action.dataset.department_ids ?? []) : []}
          >
            {departments.map((d) => (
              <option key={d.id} value={d.id}>
                {d.name}
              </option>
            ))}
          </select>
        </label>
      )}
      {action.kind === "create" && (
        <>
          <label>
            Embedding 模型
            {models ? (
              <select name="model" required defaultValue={models.defaultId}>
                <option value="" disabled>
                  请选择 Embedding 模型
                </option>
                {models.options.map((model) => (
                  <option key={model.id} value={model.id}>
                    {model.label}
                  </option>
                ))}
              </select>
            ) : (
              <span className="dataset-hint">{modelError || "正在加载模型…"}</span>
            )}
          </label>
          {modelError && (
            <button
              type="button"
              className="button"
              onClick={() => {
                setModelError("");
                setModelRevision((revision) => revision + 1);
              }}
            >
              重新加载模型
            </button>
          )}
          {models?.options.length === 0 && (
            <p className="dataset-hint">
              当前没有可选的 Embedding 模型，请先在<a href={modelsHref}>原版模型设置</a>中添加。
            </p>
          )}
          <label>
            解析方式
            <select
              name="parser"
              required
              value={selectedParser}
              disabled={!catalog}
              onChange={(event) => setParser(event.target.value)}
            >
              <option value="" disabled>
                {catalog ? "请选择解析方式" : "正在加载解析选项…"}
              </option>
              {parserOptions.length > 0 && (
                <optgroup label="内置解析器">
                  {parserOptions.map((option) => (
                    <option key={option.id} value={"builtin:" + option.id}>
                      {parserLabel(option)}
                    </option>
                  ))}
                </optgroup>
              )}
              {pipelineOptions.map((pipeline) => (
                <optgroup key={pipeline.id} label={pipeline.name}>
                  {pipeline.versions.map((version) => (
                    <option key={version.id} value={"pipeline:" + pipeline.id + ":" + version.id}>
                      {pipeline.name} · {version.alias || version.name || version.id}
                    </option>
                  ))}
                </optgroup>
              ))}
            </select>
          </label>
          {!!catalog?.unavailable.length && (
            <p className="dataset-hint">
              暂时无法加载{catalog.unavailable.join("、")}。关闭后可刷新列表重试。
            </p>
          )}
        </>
      )}
    </FormDialog>
  );
}
