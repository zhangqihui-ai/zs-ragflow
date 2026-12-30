import { useEffect, useRef, useState, type ChangeEvent, type MouseEvent } from "react";
import { RefreshCw, Search, Table2 } from "lucide-react";
import { useQueryClient } from "@tanstack/react-query";
import { Dialog } from "./dialogs";
import { connector, sourceError, type SourceDetail } from "./external-api";
import { databaseName, type Scope } from "./database-model";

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
const steps = ["连接配置", "同步与选表", "高级设置"];
const Intervals = [5, 15, 30, 60, 360, 720, 1440];
const DefaultInterval = 60;
export function DatabaseEditor({
  source,
  entry,
  close,
}: {
  source: string;
  entry?: SourceEntry;
  close: () => void;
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
  const [interval, setIntervalChoice] = useState(String(DefaultInterval));
  const [customMinutes, setCustomMinutes] = useState("");
  const [timeoutSeconds, setTimeoutSeconds] = useState("1740");
  const [step, go] = useState(0);
  const [tested, test] = useState(false);
  const [busy, wait] = useState(!!entry);
  const [error, report] = useState("");
  const [tables, list] = useState<string[] | null>(null);
  const [word, search] = useState("");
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
        const minutes = d.refresh_freq ?? DefaultInterval;
        const preset = Intervals.includes(minutes);
        setIntervalChoice(preset ? String(minutes) : "custom");
        setCustomMinutes(preset ? "" : String(minutes));
        setTimeoutSeconds(String(d.timeout_secs ?? 1740));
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
  const snapshot = mysql && cfg.sync_mode === "table_xlsx";
  const custom = interval === "custom";
  const minutes = Number(custom ? customMinutes : interval);
  const seconds = Number(timeoutSeconds);
  function chooseInterval(e: ChangeEvent<HTMLSelectElement>) {
    setIntervalChoice(e.target.value);
  }
  function changeMinutes(e: ChangeEvent<HTMLInputElement>) {
    setCustomMinutes(e.target.value);
  }
  function changeTimeout(e: ChangeEvent<HTMLInputElement>) {
    setTimeoutSeconds(e.target.value);
  }
  const term = word.trim().toLowerCase();
  const visible = tables?.filter((n) => n.toLowerCase().includes(term)) ?? [];
  const available = new Set(tables);
  const configured = new Set(cfg.tables);
  const checked =
    cfg.table_scope === "selected"
      ? configured
      : new Set(tables?.filter((name) => cfg.table_scope === "all" || !configured.has(name)));
  const missing = tables ? [...checked].filter((name) => !available.has(name)) : [];
  const count = checked.size - missing.length;
  const visibleChecked = visible.filter((n) => checked.has(n)).length;
  const allBox = useRef<HTMLInputElement>(null);
  useEffect(() => {
    if (allBox.current) {
      allBox.current.indeterminate = visibleChecked > 0 && visibleChecked < visible.length;
    }
  }, [visibleChecked, visible.length, step, cfg.table_scope, sql]);
  function change(e: ChangeEvent<HTMLInputElement | HTMLTextAreaElement | HTMLSelectElement>) {
    const { name: key, value, type } = e.target;
    const v = type === "number" ? Number(value) : value;
    if (step === 0) {
      test(false);
      list(null);
    }
    if (key === "username" || key === "password")
      set({ ...cfg, credentials: { ...cfg.credentials, [key]: value } });
    else set({ ...cfg, [key]: v });
  }
  function input(
    key: keyof Config | "username" | "password",
    label: string,
    type = "text",
    min = 1,
  ) {
    const value = key === "username" || key === "password" ? cfg.credentials[key] : cfg[key];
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
  function selectTables(names: string[], enabled: boolean) {
    const next = new Set(checked);
    for (const name of names) {
      if (enabled) next.add(name);
      else next.delete(name);
    }
    set({ ...cfg, table_scope: "selected", tables: [...next] });
  }
  function toggle(e: ChangeEvent<HTMLInputElement>) {
    selectTables([e.target.value], e.target.checked);
  }
  function toggleVisible(e: ChangeEvent<HTMLInputElement>) {
    selectTables(visible, e.target.checked);
  }
  function removeMissing() {
    selectTables(missing, false);
  }
  function clear() {
    set({ ...cfg, table_scope: "selected", tables: [] });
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
    if (!Number.isSafeInteger(minutes) || minutes < 1) {
      go(2);
      report("同步间隔请填写至少 1 分钟的整数。");
      return;
    }
    if (!Number.isSafeInteger(seconds) || seconds < 1 || seconds > 86400) {
      go(2);
      report("单次超时请填写 1 至 86400 之间的整数秒数。");
      return;
    }
    if (
      ![cfg.batch_size, cfg.port].every((n) => Number.isInteger(n) && n > 0) ||
      cfg.port > 65535 ||
      cfg.max_rows_per_file < 0 ||
      !Number.isInteger(cfg.max_rows_per_file)
    ) {
      report("请检查端口、批次大小和单文件最大行数");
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
        refresh_freq: minutes,
        timeout_secs: seconds,
        catalog_version: original?.catalog_version,
        confirm_projection: sql && cfg.query !== original?.config.query,
      });
      void client.invalidateQueries({ queryKey: ["data-source"] });
      if (id) {
        void client.invalidateQueries({ queryKey: ["db-catalog", id] });
        void client.invalidateQueries({ queryKey: ["source-logs", id] });
      }
      close();
    } catch (e) {
      report(sourceError(e));
    } finally {
      wait(false);
    }
  }
  const columnSettings = (
    <>
      <div className="db-pair">
        <label>
          ID 列（可选）
          <input
            name="id_column"
            value={cfg.id_column ?? ""}
            onChange={change}
            placeholder="例如 id"
          />
          <small>
            {snapshot
              ? "按此列排序后导出，建议选择唯一且稳定的列。"
              : "唯一标识每条记录，便于更新对应的知识库文档。"}
          </small>
        </label>
        {!snapshot && (
          <label>
            时间戳列（可选）
            <input
              name="timestamp_column"
              value={cfg.timestamp_column ?? ""}
              onChange={change}
              placeholder="例如 updated_at"
            />
            <small>按此列筛选新增和更新的记录。留空时每次读取全部记录。</small>
          </label>
        )}
      </div>
      <label>
        自定义 SQL（可选）
        <textarea
          name="query"
          rows={3}
          value={cfg.query}
          onChange={change}
          placeholder="仅支持只读查询"
        />
        <small>
          填写后按查询结果同步，忽略选表范围和字段开关。请在查询中明确指定允许同步的列。
        </small>
      </label>
    </>
  );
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
            {mysql &&
              (sql ? (
                <p>自定义 SQL 优先，选表草稿已保留。</p>
              ) : (
                <section className="db-picker">
                  <div className="db-picker-title">
                    <strong aria-live="polite">
                      选择数据表{tables && "（" + count + " / " + available.size + "）"}
                    </strong>
                    <button onClick={connect} title="刷新表清单">
                      <RefreshCw size={14} /> 刷新
                    </button>
                  </div>
                  <label className="form-field">
                    <Search size={15} />
                    <input
                      type="search"
                      aria-label="搜索表名"
                      placeholder="搜索表名"
                      value={word}
                      onChange={query}
                    />
                  </label>
                  <div className="db-picker-box">
                    <div className="db-picker-head">
                      <label>
                        <input
                          ref={allBox}
                          type="checkbox"
                          disabled={!visible.length}
                          checked={visible.length > 0 && visibleChecked === visible.length}
                          onChange={toggleVisible}
                        />
                        {term ? "全选搜索结果（" + visible.length + "）" : "全选"}
                      </label>
                      <button onClick={clear} disabled={!checked.size}>
                        全部清空
                      </button>
                    </div>
                    <div className="db-picker-list">
                      {visible.map((n) => (
                        <label key={n}>
                          <input
                            type="checkbox"
                            value={n}
                            checked={checked.has(n)}
                            onChange={toggle}
                          />
                          <Table2 size={14} />
                          <span className="truncate" title={n}>
                            {n}
                          </span>
                        </label>
                      ))}
                      {!visible.length && (
                        <p>{!tables ? "请刷新表清单" : term ? "没有匹配的数据表" : "暂无数据表"}</p>
                      )}
                    </div>
                  </div>
                  {missing.length > 0 && (
                    <div className="db-picker-title">
                      <p role="alert">失效表：{missing.join("、")}</p>
                      <button onClick={removeMissing}>移除失效表</button>
                    </div>
                  )}
                  {tables && !count && <p>未选择有效表，保存后暂停同步。</p>}
                </section>
              ))}
          </>
        )}
        {step === 2 && (
          <section className="db-advanced">
            <div className="db-pair">
              <div className="db-frequency">
                <label>
                  同步间隔
                  <select value={interval} onChange={chooseInterval}>
                    {Intervals.map((n) => (
                      <option key={n} value={n}>
                        {n < 60 ? n + " 分钟" : n / 60 + " 小时"}
                        {n === DefaultInterval ? "（默认）" : ""}
                      </option>
                    ))}
                    <option value="custom">自定义</option>
                  </select>
                </label>
                {custom && (
                  <label>
                    自定义间隔（分钟）
                    <input
                      type="number"
                      min={1}
                      step={1}
                      placeholder="输入正整数"
                      value={customMinutes}
                      onChange={changeMinutes}
                    />
                  </label>
                )}
                <small>
                  {snapshot
                    ? "每次读取完整表快照，间隔越短，源库负载越高。"
                    : "两次定时同步之间的等待时间，默认 60 分钟。"}
                </small>
              </div>
              <label>
                单次超时（秒）
                <input
                  type="number"
                  min={1}
                  max={86400}
                  step={1}
                  value={timeoutSeconds}
                  onChange={changeTimeout}
                />
                <small>单次同步的执行时限，超时后中止任务。默认 1740 秒（29 分钟）。</small>
              </label>
            </div>
            {snapshot ? (
              <details open={!!original?.config.id_column || !!original?.config.query}>
                <summary>
                  更多参数 <small>ID 列、自定义 SQL</small>
                </summary>
                {columnSettings}
              </details>
            ) : (
              <>
                <label>
                  批次大小（行）
                  <input
                    type="number"
                    name="batch_size"
                    min={1}
                    step={1}
                    value={cfg.batch_size || ""}
                    onChange={change}
                  />
                  <small>每批处理的记录数。调大可减少批次数，但会增加内存占用。</small>
                </label>
                {columnSettings}
              </>
            )}
          </section>
        )}
      </fieldset>
      {error && <p role="alert">{error}</p>}
      <p>
        {id
          ? "保存配置后暂停同步，请确认结构后手动恢复。"
          : "保存后可查看表结构。关联知识库后再手动同步。"}
      </p>
      <footer>
        <button data-tested={tested} disabled={busy} value="test" onClick={connect}>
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
