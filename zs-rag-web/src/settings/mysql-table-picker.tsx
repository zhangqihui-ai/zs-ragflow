import { ChevronDown, ChevronRight, Loader2, RefreshCw, Search, Table2, X } from "lucide-react";
import {
  useCallback,
  useEffect,
  useMemo,
  useRef,
  useState,
  type ChangeEvent,
  type MouseEvent,
} from "react";
import { useFormContext, useWatch } from "react-hook-form";
import { api, readSession } from "../session";

type MySQLTablePickerProps = {
  value?: unknown;
  onChange?: (next: string[]) => void;
};

function normalizeTableList(value: unknown): string[] {
  const raw = Array.isArray(value)
    ? value
    : typeof value === "string" && value.trim()
      ? value.split(",")
      : [];
  const seen = new Set<string>();
  const out: string[] = [];
  for (const item of raw) {
    if (typeof item !== "string") continue;
    const trimmed = item.trim();
    if (!trimmed || seen.has(trimmed)) continue;
    seen.add(trimmed);
    out.push(trimmed);
  }
  return out;
}

function asTrimmedString(value: unknown): string {
  return typeof value === "string" ? value.trim() : "";
}

function asPortNumber(value: unknown): number {
  if (typeof value === "number" && Number.isFinite(value) && value > 0) {
    return value;
  }
  if (typeof value === "string") {
    const parsed = Number(value.trim());
    if (Number.isFinite(parsed) && parsed > 0) return parsed;
  }
  return 3306;
}

export function MySQLTablePicker({ value, onChange }: MySQLTablePickerProps) {
  const { control } = useFormContext();
  const [
    connectorIdValue,
    hostValue,
    portValue,
    databaseValue,
    usernameValue,
    passwordValue,
    queryValue,
  ] = useWatch({
    control,
    name: [
      "id",
      "config.host",
      "config.port",
      "config.database",
      "config.credentials.username",
      "config.credentials.password",
      "config.query",
    ],
  });

  const connectorId = asTrimmedString(connectorIdValue);
  const host = asTrimmedString(hostValue);
  const port = asPortNumber(portValue);
  const database = asTrimmedString(databaseValue);
  const username = asTrimmedString(usernameValue);
  const password = typeof passwordValue === "string" ? passwordValue : "";
  const customQuery = asTrimmedString(queryValue);

  const selected = useMemo(() => normalizeTableList(value), [value]);
  const selectedSet = useMemo(() => new Set(selected), [selected]);

  const [fetchedTables, setFetchedTables] = useState<string[] | null>(null);
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState("");
  const [search, setSearch] = useState("");
  const [expanded, setExpanded] = useState(true);
  const autoLoadedKeyRef = useRef("");
  const autoCollapsedIdRef = useRef("");
  const selectAllRef = useRef<HTMLInputElement>(null);

  const fetchedSet = useMemo(
    () => (fetchedTables ? new Set(fetchedTables) : null),
    [fetchedTables],
  );

  const allTables = useMemo(() => {
    const merged: string[] = [];
    const seen = new Set<string>();
    for (const name of fetchedTables ?? []) {
      if (!seen.has(name)) {
        seen.add(name);
        merged.push(name);
      }
    }
    for (const name of selected) {
      if (!seen.has(name)) {
        seen.add(name);
        merged.push(name);
      }
    }
    return merged;
  }, [fetchedTables, selected]);

  const visibleTables = useMemo(() => {
    const needle = search.trim().toLowerCase();
    if (!needle) return allTables;
    return allTables.filter((name) => name.toLowerCase().includes(needle));
  }, [allTables, search]);

  const visibleSelectedCount = useMemo(
    () => visibleTables.filter((name) => selectedSet.has(name)).length,
    [visibleTables, selectedSet],
  );
  const allVisibleSelected =
    visibleTables.length > 0 && visibleSelectedCount === visibleTables.length;
  const someVisibleSelected =
    visibleSelectedCount > 0 && visibleSelectedCount < visibleTables.length;

  useEffect(() => {
    if (selectAllRef.current) {
      selectAllRef.current.indeterminate = someVisibleSelected;
    }
  }, [someVisibleSelected]);

  const loadTables = useCallback(
    async (expandAfter = false) => {
      if (!host || !database || !username || !password) {
        setError("请先填写主机、数据库名、用户名和密码");
        return;
      }
      setLoading(true);
      setError("");
      try {
        const targetId = connectorId || "mysql";
        const data = await api<{ tables?: string[] }>(
          `/api/v1/connectors/${encodeURIComponent(targetId)}/tables`,
          {
            method: "POST",
            body: JSON.stringify({
              source: "mysql",
              config: {
                host,
                port,
                database,
                credentials: {
                  username,
                  password,
                },
              },
            }),
          },
          readSession(),
        );
        setFetchedTables(Array.isArray(data?.tables) ? data.tables : []);
        if (expandAfter) {
          setExpanded(true);
        }
      } catch (err) {
        const message =
          err instanceof Error && err.message
            ? err.message
            : "加载数据表失败，请检查数据库连接信息。";
        setError(message);
      } finally {
        setLoading(false);
      }
    },
    [connectorId, host, port, database, username, password],
  );

  const handleLoadClick = useCallback(() => {
    void loadTables(fetchedTables === null);
  }, [fetchedTables, loadTables]);

  useEffect(() => {
    if (!connectorId || selected.length === 0) return;
    if (autoCollapsedIdRef.current === connectorId) return;
    autoCollapsedIdRef.current = connectorId;
    setExpanded(false);
  }, [connectorId, selected.length]);

  useEffect(() => {
    if (!connectorId || !host || !database || !username || !password) return;
    if (autoLoadedKeyRef.current === connectorId) return;
    autoLoadedKeyRef.current = connectorId;
    void loadTables(false);
  }, [connectorId, host, database, username, password, loadTables]);

  const handleToggleExpanded = useCallback(() => {
    setExpanded((prev) => !prev);
  }, []);

  const handleRemoveSelected = useCallback(
    (event: MouseEvent<HTMLButtonElement>) => {
      const tableName = event.currentTarget.dataset.table;
      if (!tableName) return;
      onChange?.(selected.filter((name) => name !== tableName));
    },
    [onChange, selected],
  );

  const handleSearchChange = useCallback((event: ChangeEvent<HTMLInputElement>) => {
    setSearch(event.target.value);
  }, []);

  const handleToggleTable = useCallback(
    (event: ChangeEvent<HTMLInputElement>) => {
      const tableName = event.target.value;
      if (!tableName) return;
      const next = event.target.checked
        ? selectedSet.has(tableName)
          ? selected
          : [...selected, tableName]
        : selected.filter((name) => name !== tableName);
      onChange?.(next);
    },
    [onChange, selected, selectedSet],
  );

  const handleToggleAll = useCallback(() => {
    if (visibleTables.length === 0) return;
    if (allVisibleSelected) {
      const visibleSet = new Set(visibleTables);
      onChange?.(selected.filter((name) => !visibleSet.has(name)));
      return;
    }
    const next = [...selected];
    for (const name of visibleTables) {
      if (!selectedSet.has(name)) {
        next.push(name);
      }
    }
    onChange?.(next);
  }, [allVisibleSelected, onChange, selected, selectedSet, visibleTables]);

  const handleClear = useCallback(() => {
    onChange?.([]);
  }, [onChange]);

  const countLabel =
    fetchedTables !== null
      ? `(${selected.length} / ${allTables.length})`
      : selected.length > 0
        ? `(已选 ${selected.length})`
        : "";

  const showSearch = allTables.length > 0;

  return (
    <div className="mysql-table-picker">
      <div className="mysql-table-picker-header">
        <button
          type="button"
          className="mysql-table-picker-toggle-btn"
          aria-expanded={expanded}
          onClick={handleToggleExpanded}
        >
          {expanded ? (
            <ChevronDown size={14} aria-hidden="true" />
          ) : (
            <ChevronRight size={14} aria-hidden="true" />
          )}
          <span>{expanded ? "收起列表" : "展开选择"}</span>
          <span className="mysql-table-picker-count">{countLabel || "不选则同步全部表"}</span>
        </button>
        <button
          type="button"
          className="mysql-table-picker-load-btn"
          onClick={handleLoadClick}
          disabled={loading}
        >
          {loading ? (
            <Loader2 size={13} className="animate-spin" aria-hidden="true" />
          ) : (
            <RefreshCw size={13} aria-hidden="true" />
          )}
          <span>{fetchedTables !== null ? "刷新" : "加载数据表"}</span>
        </button>
      </div>

      {selected.length > 0 && (
        <div className="mysql-table-picker-selected" aria-label="已选数据表">
          {selected.map((name) => {
            const missing = fetchedSet !== null && !fetchedSet.has(name);
            return (
              <span key={name} className="mysql-table-picker-chip" title={name}>
                <Table2 size={12} className="mysql-table-picker-chip-icon" aria-hidden="true" />
                <span className="mysql-table-picker-chip-name">{name}</span>
                {missing && <span className="mysql-table-picker-missing">(不存在)</span>}
                <button
                  type="button"
                  className="mysql-table-picker-chip-remove"
                  data-table={name}
                  aria-label={`移除 ${name}`}
                  onClick={handleRemoveSelected}
                >
                  <X size={12} aria-hidden="true" />
                </button>
              </span>
            );
          })}
        </div>
      )}

      {customQuery && (
        <p className="mysql-table-picker-hint">
          已填写自定义 SQL 查询，同步时将以 SQL 结果为准，忽略此处勾选的数据表。
        </p>
      )}

      {error && (
        <p className="mysql-table-picker-error" role="alert">
          {error}
        </p>
      )}

      {expanded && (
        <>
          {showSearch && (
            <div className="form-field mysql-table-picker-search">
              <Search size={14} aria-hidden="true" />
              <input
                type="text"
                placeholder="搜索"
                aria-label="搜索数据表"
                value={search}
                onChange={handleSearchChange}
              />
            </div>
          )}

          <div className="mysql-table-picker-card">
            <div className="mysql-table-picker-select-all">
              <label className="mysql-table-picker-check-label">
                <input
                  ref={selectAllRef}
                  type="checkbox"
                  checked={allVisibleSelected}
                  disabled={visibleTables.length === 0}
                  onChange={handleToggleAll}
                />
                <span>全选</span>
              </label>
              {selected.length > 0 ? (
                <button
                  type="button"
                  className="mysql-table-picker-clear-btn"
                  onClick={handleClear}
                >
                  清空
                </button>
              ) : (
                <span className="mysql-table-picker-hint">不选则同步全部表</span>
              )}
            </div>

            <div className="mysql-table-picker-list">
              {allTables.length === 0 ? (
                <p className="mysql-table-picker-empty">
                  {fetchedTables === null
                    ? "填写上方数据库连接信息后，点击「加载数据表」选择要同步的表；不选则默认同步全部表。"
                    : "当前数据库中没有可同步的数据表。"}
                </p>
              ) : visibleTables.length === 0 ? (
                <p className="mysql-table-picker-empty">未找到匹配的数据表。</p>
              ) : (
                visibleTables.map((name) => {
                  const isSelected = selectedSet.has(name);
                  const missing = fetchedSet !== null && !fetchedSet.has(name);
                  return (
                    <label
                      key={name}
                      className="mysql-table-picker-item"
                      data-selected={isSelected ? "true" : undefined}
                    >
                      <input
                        type="checkbox"
                        value={name}
                        checked={isSelected}
                        onChange={handleToggleTable}
                      />
                      <Table2 size={15} className="mysql-table-picker-icon" aria-hidden="true" />
                      <span className="mysql-table-picker-name" title={name}>
                        {name}
                      </span>
                      {missing && <span className="mysql-table-picker-missing">(不存在)</span>}
                    </label>
                  );
                })
              )}
            </div>
          </div>
        </>
      )}
    </div>
  );
}

export function renderMySQLTablePicker(fieldProps: Record<string, unknown>) {
  return (
    <MySQLTablePicker
      value={fieldProps.value}
      onChange={fieldProps.onChange as ((next: string[]) => void) | undefined}
    />
  );
}
