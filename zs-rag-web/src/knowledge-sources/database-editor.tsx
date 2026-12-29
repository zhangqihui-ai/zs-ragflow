import { useEffect, useState, type ChangeEvent, type MouseEvent } from "react";
import { useQueryClient } from "@tanstack/react-query";
import { Dialog } from "./dialogs";
import { connector, sourceError, type SourceDetail } from "./external-api";
import { databaseName, selected, type Scope } from "./database-model";

type Config = {
  host: string;
  sslmode?: string;
  connect_timeout?: number;
  port: number;
  database: string;
  credentials: { username: string; password: string };
  query: string;
  content_columns: string;
  metadata_columns: string;
  id_column: string;
  timestamp_column: string;
  file_extension: string;
  batch_size: number;
  sync_mode: string;
  max_rows_per_file: number;
  table_scope: Scope;
  tables: string[];
};
const choices = { all: "同步全部表", selected: "手动选择", except: "排除指定表" };
const steps = ["连接配置", "同步与选表", "高级设置"];
export function DatabaseEditor({
  source,
  entry,
  close,
  saved,
}: {
  source: string;
  entry?: SourceEntry;
  close: () => void;
  saved?: () => void;
}) {
  const mysql = source === "mysql";
  const client = useQueryClient();
  const [cfg, set] = useState<Config>({
    host: "",
    port: mysql ? 3306 : 5432,
    database: "",
    ...(!mysql ? { sslmode: "prefer", connect_timeout: 10 } : {}),
    credentials: { username: "", password: "" },
    query: "",
    content_columns: "",
    metadata_columns: "",
    id_column: "",
    timestamp_column: "",
    file_extension: ".txt",
    batch_size: 100,
    sync_mode: mysql ? "table_xlsx" : "row",
    max_rows_per_file: 5000,
    table_scope: "all",
    tables: [],
  });
  const [name, setName] = useState(entry?.name ?? "");
  const [timing, schedule] = useState({ refresh_freq: 60, timeout_secs: 1740 });
  const [step, go] = useState(0);
  const [tested, test] = useState(false);
  const [busy, wait] = useState(!!entry);
  const [error, report] = useState("");
  const [tables, list] = useState<string[] | null>(null);
  const [word, search] = useState("");
  const [drafts, draft] = useState<Record<Scope, string[]>>({ all: [], selected: [], except: [] });
  const [original, remember] = useState<SourceDetail>();
  const id = entry?.id;
  useEffect(() => {
    if (!id) return;
    const controller = new AbortController();
    connector<SourceDetail>("/" + id, "GET", undefined, controller.signal)
      .then((d) => {
        const c = d.config as unknown as Config;
        const tables = Array.isArray(c.tables)
          ? c.tables
          : String(c.tables ?? "")
              .split(",")
              .map((s) => s.trim())
              .filter(Boolean);
        const scope = c.table_scope || (tables.length ? "selected" : "all");
        set((prev) => ({
          ...prev,
          ...c,
          table_scope: scope,
          tables,
          query: c.query ?? "",
          credentials: {
            username: c.credentials?.username ?? "",
            password: c.credentials?.password ?? "",
          },
        }));
        draft((prev) => ({ ...prev, [scope]: tables }));
        schedule({ refresh_freq: d.refresh_freq, timeout_secs: d.timeout_secs });
        remember(d);
      })
      .catch((e) => {
        if (!controller.signal.aborted) report(sourceError(e));
      })
      .finally(() => {
        if (!controller.signal.aborted) wait(false);
      });
    return () => controller.abort();
  }, [id]);
  const sql = !!cfg.query.trim();
  const filtered = tables?.filter((n) => n.toLowerCase().includes(word.toLowerCase())) ?? [];
  const count = tables?.filter((n) => selected(cfg.table_scope, cfg.tables, n)).length;
  const missing = cfg.tables.filter((n) => tables && !tables.includes(n));
  function change(e: ChangeEvent<HTMLInputElement | HTMLTextAreaElement | HTMLSelectElement>) {
    const { name: key, value, type } = e.target;
    const v = type === "number" ? Number(value) : value;
    if (step === 0) {
      test(false);
      list(null);
    }
    if (key === "username" || key === "password")
      set({ ...cfg, credentials: { ...cfg.credentials, [key]: value } });
    else if (key in timing) schedule({ ...timing, [key]: v });
    else set({ ...cfg, [key]: v });
  }
  function input(
    key: keyof Config | "username" | "password" | keyof typeof timing,
    label: string,
    type = "text",
    min = 1,
  ) {
    const value =
      key === "username" || key === "password"
        ? cfg.credentials[key]
        : key in timing
          ? timing[key as keyof typeof timing]
          : cfg[key as keyof Config];
    return (
      <label>
        {label}
        <input
          name={key}
          type={type}
          min={min}
          value={String(value ?? "")}
          onChange={change}
          autoComplete={type === "password" ? "new-password" : "off"}
        />
      </label>
    );
  }
  function choose(e: ChangeEvent<HTMLInputElement>) {
    const scope = e.target.value as Scope;
    draft({ ...drafts, [cfg.table_scope]: cfg.tables });
    set({ ...cfg, table_scope: scope, tables: drafts[scope] });
  }
  function toggle(e: ChangeEvent<HTMLInputElement>) {
    const { value, checked } = e.target;
    set({
      ...cfg,
      tables: checked ? [...cfg.tables, value] : cfg.tables.filter((x) => x !== value),
    });
  }
  function remove(e: MouseEvent<HTMLButtonElement>) {
    const n = e.currentTarget.value;
    set({ ...cfg, tables: cfg.tables.filter((x) => x !== n) });
  }
  function all() {
    set({ ...cfg, tables: [...new Set([...cfg.tables, ...filtered])] });
  }
  function clear() {
    set({ ...cfg, tables: [] });
  }
  function query(e: ChangeEvent<HTMLInputElement>) {
    search(e.target.value);
  }
  function rename(e: ChangeEvent<HTMLInputElement>) {
    setName(e.target.value);
  }
  function navigate(e: MouseEvent<HTMLButtonElement>) {
    go(Number(e.currentTarget.value));
    report("");
  }
  async function connect(e: MouseEvent<HTMLButtonElement>) {
    wait(true);
    report("");
    const base = "/" + (id || source);
    const probe = e.currentTarget.value === "test";
    try {
      if (probe) {
        test(false);
        await connector(base + "/test", "POST", { source, config: cfg });
        test(true);
      }
      if (mysql) {
        const result = await connector<{ tables: string[] }>(base + "/tables", "POST", {
          source,
          config: cfg,
        });
        list(result.tables);
      }
    } catch (e) {
      report(sourceError(e));
    } finally {
      wait(false);
    }
  }
  async function save() {
    if (!name.trim()) {
      go(0);
      report("请填写连接名称");
      return;
    }
    if (!tested || busy) return;
    if (
      ![cfg.batch_size, cfg.port, timing.refresh_freq, timing.timeout_secs].every(
        (n) => Number.isInteger(n) && n > 0,
      ) ||
      cfg.port > 65535 ||
      cfg.max_rows_per_file < 0 ||
      !Number.isInteger(cfg.max_rows_per_file)
    ) {
      report("请检查端口、批次、同步时间和行数");
      return;
    }
    if (
      sql &&
      cfg.query !== original?.config.query &&
      !window.confirm(
        "自定义 SQL 优先于选表和源字段开关。请确认 SQL 结果列可以同步，已禁用的源字段不会自动从结果中过滤。",
      )
    )
      return;
    wait(true);
    report("");
    try {
      const config = { ...cfg };
      if (
        mysql &&
        config.sync_mode === "table_xlsx" &&
        !sql &&
        (original?.config.query || original?.config.sync_mode === "row" || !original)
      )
        config.content_columns = "";
      if (!mysql) {
        config.table_scope = "all";
        config.tables = [];
      }
      await connector(id ? "/" + id : "", id ? "PATCH" : "POST", {
        source,
        name: name.trim(),
        config,
        ...timing,
        catalog_version: original?.catalog_version,
        confirm_projection: sql && cfg.query !== original?.config.query,
      });
      void client.invalidateQueries({ queryKey: ["data-source"] });
      saved?.();
      close();
    } catch (e) {
      report(sourceError(e));
    } finally {
      wait(false);
    }
  }
  return (
    <Dialog title={(id ? "编辑" : "添加") + " · " + databaseName(source)} close={close} busy={busy}>
      <div className="ks-steps">
        {steps.map((s, i) => (
          <button
            key={s}
            aria-current={step === i ? "step" : undefined}
            value={i}
            onClick={navigate}
            disabled={busy || (i > 0 && !tested)}
          >
            {s}
          </button>
        ))}
      </div>
      <fieldset disabled={busy} className="db-form">
        {step === 0 && (
          <>
            <label>
              名称
              <input value={name} onChange={rename} />
            </label>
            <div className="db-pair">
              {input("host", "主机")}
              {input("port", "端口", "number")}
            </div>
            {input("database", "数据库")}
            {input("username", "用户名")}
            {input("password", "密码", "password")}
            {!mysql && (
              <div className="db-pair">
                <label>
                  SSL 模式
                  <select name="sslmode" value={cfg.sslmode} onChange={change}>
                    {["disable", "allow", "prefer", "require", "verify-ca", "verify-full"].map(
                      (x) => (
                        <option key={x}>{x}</option>
                      ),
                    )}
                  </select>
                </label>
                {input("connect_timeout", "连接超时（秒）", "number")}
              </div>
            )}
          </>
        )}
        {step === 1 && (
          <>
            {mysql ? (
              <div className="db-pair">
                <label>
                  同步模式
                  <select name="sync_mode" value={cfg.sync_mode} onChange={change}>
                    <option value="table_xlsx">按表生成 Excel</option>
                    <option value="row">按行生成文档</option>
                  </select>
                </label>
                {cfg.sync_mode === "table_xlsx" &&
                  input("max_rows_per_file", "单文件最大行数（0 不拆分）", "number", 0)}
              </div>
            ) : (
              <p>按行生成文档 · public 范围</p>
            )}
            {(!mysql || cfg.sync_mode === "row" || sql) &&
              input("content_columns", sql ? "SQL 结果内容列（逗号分隔）" : "内容列（逗号分隔）")}
            {(!mysql || cfg.sync_mode === "row") && (
              <div className="db-pair">
                {input("metadata_columns", "元数据列")}
                {input("file_extension", "扩展名")}
              </div>
            )}
            {mysql && (
              <>
                <div className="ks-top">
                  <strong>同步表范围</strong>
                  <button onClick={connect}>刷新表清单</button>
                </div>
                {sql ? (
                  <p>自定义 SQL 优先，选表草稿已保留。</p>
                ) : (
                  <>
                    <div className="db-ranges">
                      {Object.entries(choices).map(([k, v]) => (
                        <label key={k}>
                          <input
                            type="radio"
                            checked={cfg.table_scope === k}
                            value={k}
                            onChange={choose}
                          />
                          {v}
                        </label>
                      ))}
                    </div>
                    <small>
                      {cfg.table_scope === "all"
                        ? "同步当前已确认的全部表；源库新增表需在「检查结构变更」确认后纳入。"
                        : cfg.table_scope === "selected"
                          ? "仅同步已勾选的表；清空后暂停同步，源库新增表不自动纳入。"
                          : "同步除排除项外已确认的表；源库新增表在「检查结构变更」确认后自动纳入，除非已排除。"}
                    </small>
                    {cfg.table_scope !== "all" && (
                      <>
                        <div className="ks-tools">
                          <input
                            type="search"
                            placeholder="搜索表名"
                            value={word}
                            onChange={query}
                          />
                          <button onClick={all}>全选筛选结果</button>
                          <button onClick={clear}>清空</button>
                        </div>
                        <div className="ks-chosen">
                          {cfg.tables.map((n) => (
                            <button key={n} value={n} onClick={remove}>
                              {n} ×
                            </button>
                          ))}
                        </div>
                        <div className="ks-options">
                          {filtered.map((n) => (
                            <label key={n}>
                              <input
                                type="checkbox"
                                value={n}
                                checked={cfg.tables.includes(n)}
                                onChange={toggle}
                              />
                              {n}
                            </label>
                          ))}
                        </div>
                      </>
                    )}
                    {missing.length > 0 && <p role="alert">失效表　{missing.join("、")}</p>}
                    <p>
                      {count === 0
                        ? "没有有效表，保存后暂停同步"
                        : count === undefined
                          ? "请刷新表清单"
                          : "将同步 " + count + " 张表"}
                    </p>
                  </>
                )}
              </>
            )}
          </>
        )}
        {step === 2 && (
          <>
            <div className="db-pair">
              {input("id_column", "ID 列")}
              {input("timestamp_column", "时间戳列")}
              {input("batch_size", "批次大小", "number")}
              {input("refresh_freq", "同步间隔（分钟）", "number")}
              {input("timeout_secs", "超时（秒）", "number")}
            </div>
            <label>
              自定义 SQL
              <textarea name="query" rows={4} value={cfg.query} onChange={change} />
            </label>
            <p>填写后将使用 SQL 结果列，忽略源表范围。请仅使用只读查询。</p>
          </>
        )}
      </fieldset>
      {error && <p role="alert">{error}</p>}
      <p>
        {id
          ? "保存配置后暂停同步，请确认结构后手动恢复。"
          : "保存后可查看表结构。关联知识库后再手动同步。"}
      </p>
      <footer>
        <button disabled={busy} value="test" onClick={connect}>
          {tested ? "✓ 测试通过" : "测试连接"}
        </button>
        {step > 0 && (
          <button disabled={busy} value={step - 1} onClick={navigate}>
            上一步
          </button>
        )}
        {step < 2 && (
          <button disabled={busy || !tested} value={step + 1} onClick={navigate}>
            下一步
          </button>
        )}
        <button className="ks-primary" disabled={busy || !tested} onClick={save}>
          保存
        </button>
      </footer>
    </Dialog>
  );
}
