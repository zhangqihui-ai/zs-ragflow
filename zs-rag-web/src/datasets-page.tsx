import { LayoutGrid, List, Plus, RefreshCw, Search } from "lucide-react";
import { useCallback, useEffect, useRef, useState } from "react";
import datasetIcon from "../../web/src/assets/svg/home-icon/datasets-bri.svg";
import datasetIconDark from "../../web/src/assets/svg/home-icon/datasets.svg";
import type { AccountProfile } from "./account-avatar";
import { DatasetDialog, type DatasetAction, type ParserCatalog } from "./dataset-dialog";
import {
  builtinParsers,
  listDatasets,
  listOwners,
  pipelines,
  type BuiltinParser,
  type DatasetPermission,
  type DatasetOwner,
  type DatasetRow,
  type Pipeline,
} from "./datasets-api";
import { Pagination } from "./pagination";
import { DatasetTable, DatasetGroupToggle, DatasetViews, type DatasetView } from "./dataset-views";
import { api, ApiError, clearSession, loginUrl, readSession } from "./session";

const DatasetGroupTitles: Record<DatasetPermission, string> = {
  me: "个人知识库",
  department: "部门知识库",
  team: "企业知识库",
};
const pageSizes = [10, 20, 50, 100];
const defaultPageSize = 10;

function readPreferences(key: string | undefined) {
  try {
    const saved = key ? JSON.parse(localStorage.getItem(key) ?? "null") : null;
    return {
      view: saved?.view === "list" ? ("list" as const) : ("cards" as const),
      collapsed: {
        me: saved?.collapsed?.me === true,
        department: saved?.collapsed?.department === true,
        team: saved?.collapsed?.team === true,
      },
    };
  } catch {
    return undefined;
  }
}

function initialFilters() {
  const params = new URLSearchParams(window.location.search);
  return {
    params,
    keywords: params.get("keywords") ?? "",
    owners: params.get("owner_ids")?.split(",").filter(Boolean) ?? [],
    create: params.get("isCreate") === "true",
  };
}

function useDatasetGroup(
  key: DatasetPermission,
  {
    token,
    filters,
    revision,
    view,
    onError,
    params,
  }: {
    token: string | undefined;
    filters: string;
    revision: number;
    view: DatasetView;
    onError: (reason: unknown) => string;
    params: URLSearchParams;
  },
) {
  const [retryCount, setRetryCount] = useState(0);
  function retry() {
    setRetryCount((n) => n + 1);
  }
  const [page, setPage] = useState(() => {
    const n = Number(params.get(key + "_page"));
    return Number.isSafeInteger(n) && n > 0 ? n : 1;
  });
  const [cardSize, setCardSize] = useState(() => {
    const n = Number(params.get(key + "_size") ?? params.get("page_size"));
    return pageSizes.includes(n) ? n : defaultPageSize;
  });
  const [listSize, setListSize] = useState(() => {
    const n = Number(params.get(key + "_list_size"));
    return pageSizes.includes(n) ? n : defaultPageSize;
  });
  const pageSize = view === "list" ? listSize : cardSize;
  const [result, setResult] = useState<{
    filters: string;
    page: number;
    pageSize: number;
    rows: DatasetRow[];
    total: number;
    error: string;
  }>();
  const current = result?.filters === filters ? result : undefined;
  useEffect(() => {
    if (!token) return;
    const controller = new AbortController();
    const query = new URLSearchParams(filters);
    query.set("visibility", key);
    query.set("page", String(page));
    query.set("page_size", String(pageSize));
    listDatasets(query, token, controller.signal)
      .then((response) => {
        if (controller.signal.aborted) return;
        const rows = response.data ?? [];
        const total = response.total_datasets ?? rows.length;
        const last = Math.max(1, Math.ceil(total / pageSize));
        if (page > last) {
          setPage(last);
          return;
        }
        setResult({ filters, page, pageSize, rows, total, error: "" });
      })
      .catch((reason) => {
        if (!controller.signal.aborted)
          setResult({ filters, page, pageSize, rows: [], total: 0, error: onError(reason) });
      });
    return () => controller.abort();
  }, [token, key, filters, page, pageSize, revision, retryCount, onError]);
  return {
    key,
    page,
    pageSize,
    cardSize,
    listSize,
    setPage,
    setSize: view === "list" ? setListSize : setCardSize,
    retry,
    total: current?.error ? undefined : current?.total,
    error: current?.error,
    rows: current?.page === page && current.pageSize === pageSize ? current.rows : undefined,
  };
}

export function DatasetsPage({
  readOnly,
  active,
  profile,
  workspaceId,
  detailHref,
  onOpen,
  modelsHref,
}: {
  readOnly: boolean;
  active: boolean;
  profile: AccountProfile | null | undefined;
  workspaceId?: string;
  detailHref: (id: string) => string;
  onOpen: (href: string) => void;
  modelsHref: string;
}) {
  const [token] = useState(readSession);
  const [initial] = useState(initialFilters);

  const preferenceKey =
    workspaceId && profile?.id ? "zs.datasets." + workspaceId + "." + profile.id : undefined;
  const [saved] = useState(() => readPreferences(preferenceKey));
  const requestedView = initial.params.get("view");
  const [view, setView] = useState<DatasetView>(
    requestedView === "list" || requestedView === "cards"
      ? requestedView
      : (saved?.view ?? "cards"),
  );
  const [collapsed, setCollapsed] = useState<Partial<Record<DatasetPermission, boolean>>>(
    saved?.collapsed ?? {},
  );
  useEffect(() => {
    if (!preferenceKey || !active) return;
    try {
      localStorage.setItem(preferenceKey, JSON.stringify({ view, collapsed }));
    } catch {
      // The in-memory preferences still work when storage is unavailable.
    }
  }, [preferenceKey, active, view, collapsed]);
  const [keywords, setKeywords] = useState(initial.keywords);
  const [search, setSearch] = useState(initial.keywords);
  const [owners, setOwners] = useState(initial.owners);
  const [ownerOptions, setOwnerOptions] = useState<DatasetOwner[]>([]);
  const [ownerError, setOwnerError] = useState("");
  const [catalog, setCatalog] = useState<ParserCatalog | null>(null);
  const [action, setAction] = useState<DatasetAction | null>(
    initial.create ? { kind: "create" } : null,
  );
  const [revision, setRevision] = useState(0);
  const [catalogRevision, setCatalogRevision] = useState(0);
  const [notice, setNotice] = useState("");
  const wasActive = useRef(active);
  const query = new URLSearchParams();
  if (search.trim()) query.set("keywords", search.trim());
  if (owners.length) query.set("owner_ids", owners.join(","));

  useEffect(() => {
    if (active && !wasActive.current) setRevision((value) => value + 1);
    wasActive.current = active;
  }, [active]);

  const onError = useCallback(
    (reason: unknown) => {
      if (reason instanceof ApiError && reason.status === 401 && token) {
        if (readSession() !== token) window.location.reload();
        else {
          clearSession(token);
          window.location.replace(loginUrl(true));
        }
      }
      return reason instanceof Error ? reason.message : "请求失败，请重试。";
    },
    [token],
  );

  const options = {
    token,
    filters: query.toString(),
    revision,
    view,
    onError,
    params: initial.params,
  };
  const personal = useDatasetGroup("me", options);
  const department = useDatasetGroup("department", options);
  const team = useDatasetGroup("team", options);
  const groups = [personal, department, team];
  function resetPages() {
    for (const group of groups) group.setPage(1);
  }
  if (!preferenceKey && view === "list") query.set("view", "list");
  for (const group of groups) {
    if (group.page > 1) query.set(group.key + "_page", String(group.page));
    if (group.cardSize !== defaultPageSize) query.set(group.key + "_size", String(group.cardSize));
    if (group.listSize !== defaultPageSize)
      query.set(group.key + "_list_size", String(group.listSize));
  }
  const queryString = query.toString();
  useEffect(() => {
    if (!token) window.location.replace(loginUrl());
    const sync = () => {
      if (readSession() !== token) window.location.reload();
    };
    window.addEventListener("focus", sync);
    return () => window.removeEventListener("focus", sync);
  }, [token]);

  useEffect(() => {
    const timeout = window.setTimeout(() => {
      if (search === keywords) return;
      setSearch(keywords);
      resetPages();
    }, 400);
    return () => window.clearTimeout(timeout);
  }, [keywords, search]);

  useEffect(() => {
    if (!active || !token) return;
    const params = new URLSearchParams(queryString);
    if (new URLSearchParams(location.search).get("isCreate") === "true")
      params.set("isCreate", "true");
    history.replaceState(history.state, "", location.pathname + (params.size ? "?" + params : ""));
  }, [active, queryString, token]);

  useEffect(() => {
    if (!token) return;
    const controller = new AbortController();
    listOwners(token, controller.signal)
      .then((items) => {
        if (!controller.signal.aborted) {
          setOwnerOptions(items);
          setOwnerError("");
        }
      })
      .catch((reason) => {
        if (!controller.signal.aborted) setOwnerError(onError(reason));
      });
    return () => controller.abort();
  }, [token, catalogRevision, onError]);

  useEffect(() => {
    if (!token) return;
    const controller = new AbortController();
    const { signal } = controller;
    Promise.allSettled([
      api<{ canvas: BuiltinParser[] }>(builtinParsers, { signal }, token),
      api<Pipeline[]>(pipelines, { signal }, token),
    ]).then(([builtins, versions]) => {
      if (signal.aborted) return;
      const unavailable: string[] = [];
      if (builtins.status === "rejected") {
        onError(builtins.reason);
        unavailable.push("内置解析器");
      }
      if (versions.status === "rejected") {
        onError(versions.reason);
        unavailable.push("数据管道版本");
      }
      setCatalog({
        builtins: builtins.status === "fulfilled" ? (builtins.value.canvas ?? []) : [],
        pipelines: versions.status === "fulfilled" ? (versions.value ?? []) : [],
        unavailable,
      });
    });
    return () => controller.abort();
  }, [token, catalogRevision, onError]);

  function reload() {
    setRevision((value) => value + 1);
    setCatalogRevision((value) => value + 1);
  }

  function changeOwners(next: string[]) {
    setOwners(next);
    resetPages();
  }

  function changeView(next: DatasetView) {
    if (next === view) return;
    setView(next);
    resetPages();
  }

  function openCreate() {
    setAction({ kind: "create" });
  }

  function close() {
    const current = new URL(window.location.href);
    if (current.searchParams.has("isCreate")) {
      current.searchParams.delete("isCreate");
      window.history.replaceState(null, "", current.pathname + current.search);
    }
    setAction(null);
  }

  function finish(id?: string) {
    if (id) {
      close();
      onOpen(detailHref(id));
      return;
    }
    setNotice(action?.kind === "delete" ? "知识库已删除。" : "知识库已修改。");
    close();
    reload();
  }

  if (!token)
    return (
      <main className="dashboard">
        <p role="status">正在前往登录页…</p>
      </main>
    );

  const loading = groups.some((group) => !group.rows);
  const error = groups.find((group) => group.error)?.error;
  const noResults = !loading && !error && groups.every((group) => group.total === 0);
  const isEmpty = noResults && !search.trim() && !owners.length;
  function heading({ key, total }: typeof personal) {
    function toggle() {
      setCollapsed((current) => ({ ...current, [key]: !current[key] }));
    }
    function createInGroup() {
      setAction({ kind: "create", permission: key });
    }
    const label = "新建" + DatasetGroupTitles[key];
    return (
      <span className="dataset-group-actions">
        <DatasetGroupToggle
          title={DatasetGroupTitles[key]}
          count={total}
          expanded={!collapsed[key]}
          onToggle={toggle}
        />
        {!readOnly && (
          <button
            className="icon-button"
            type="button"
            title={label}
            aria-label={label}
            onClick={createInGroup}
          >
            <Plus size={16} aria-hidden="true" />
          </button>
        )}
      </span>
    );
  }
  function groupContent(group: typeof personal) {
    const { key, rows, total, page, pageSize, setPage, setSize } = group;
    function turnPage(next: number) {
      setPage(next);
      document.getElementById("dataset-section-" + key)?.scrollIntoView({ block: "start" });
    }
    const list = view === "list";
    const expanded = !collapsed[key];
    const hint = group.error ? (
      <span role="alert">
        {group.error}{" "}
        <button type="button" className="button" onClick={group.retry}>
          重试
        </button>
      </span>
    ) : !rows ? (
      "加载中…"
    ) : !rows.length ? (
      "暂无知识库"
    ) : null;
    const content = expanded && !hint && rows && (
      <DatasetViews
        view={view}
        rows={rows}
        catalog={catalog}
        detailHref={detailHref}
        onOpen={onOpen}
        onAction={readOnly ? undefined : setAction}
      />
    );
    const pager = expanded && total !== undefined && total > pageSizes[0] && (
      <Pagination
        page={page}
        setPage={turnPage}
        total={total}
        pageSize={pageSize}
        sizes={pageSizes}
        onSizeChange={setSize}
        disabled={!rows}
      />
    );
    if (list)
      return (
        <tbody key={key} id={"dataset-section-" + key} aria-label={DatasetGroupTitles[key]}>
          <tr>
            <th scope="rowgroup" colSpan={8} className="dataset-list-heading">
              {heading(group)}
            </th>
          </tr>
          {expanded && hint && (
            <tr className="dataset-list-empty">
              <td colSpan={8}>{hint}</td>
            </tr>
          )}
          {content}
          {pager && (
            <tr className="dataset-list-pager">
              <td colSpan={8}>{pager}</td>
            </tr>
          )}
        </tbody>
      );
    return (
      <section
        key={key}
        id={"dataset-section-" + key}
        className="dataset-card-group"
        aria-label={DatasetGroupTitles[key]}
      >
        <h2>{heading(group)}</h2>
        {expanded && hint && <p className="dataset-hint">{hint}</p>}
        {content}
        {pager}
      </section>
    );
  }
  return (
    <main
      className="dashboard datasets-page"
      aria-busy={loading}
      data-empty={isEmpty}
      data-view={view}
    >
      <div className="dataset-controls">
        <label className="form-field dataset-search">
          <Search size={15} />
          <input
            aria-label="搜索知识库"
            placeholder="搜索知识库"
            value={keywords}
            onChange={(event) => setKeywords(event.target.value)}
          />
        </label>
        <details className="owner-filter">
          <summary className="button">
            所有者{owners.length > 0 ? " · " + owners.length : ""}
          </summary>
          <div className="panel owner-options">
            {ownerError && (
              <p className="auth-error" role="alert">
                {ownerError}
              </p>
            )}
            {!ownerError && !ownerOptions.length && <p className="dataset-hint">暂无所有者选项</p>}
            {ownerOptions.map((owner) => (
              <label key={owner.id}>
                <input
                  type="checkbox"
                  checked={owners.includes(owner.id)}
                  onChange={(event) =>
                    changeOwners(
                      event.target.checked
                        ? [...owners, owner.id]
                        : owners.filter((id) => id !== owner.id),
                    )
                  }
                />
                <span>
                  {owner.label || owner.id}（{owner.count}）
                </span>
              </label>
            ))}
            {owners.length > 0 && (
              <button className="button" onClick={() => changeOwners([])}>
                清除筛选
              </button>
            )}
          </div>
        </details>
        <button className="icon-button refresh" onClick={reload} aria-label="刷新知识库">
          <RefreshCw size={15} />
        </button>
        <div className="segments dataset-view-toggle" role="group" aria-label="知识库视图">
          <button type="button" aria-pressed={view === "cards"} onClick={() => changeView("cards")}>
            <LayoutGrid size={14} />
            卡片视图
          </button>
          <button type="button" aria-pressed={view === "list"} onClick={() => changeView("list")}>
            <List size={14} />
            列表视图
          </button>
        </div>
        {!readOnly && (
          <button className="button auth-primary create-dataset" onClick={openCreate}>
            <Plus size={15} />
            新建知识库
          </button>
        )}
      </div>
      {notice && (
        <p className="dataset-notice" role="status">
          {notice}
        </p>
      )}
      <div className="dataset-results">
        {isEmpty && readOnly ? (
          <p className="panel empty-text">暂无可查看的知识库</p>
        ) : isEmpty ? (
          <button
            className="dataset-empty"
            type="button"
            aria-label="新建知识库"
            aria-describedby="dataset-empty-title"
            onClick={openCreate}
          >
            <img src={datasetIcon} alt="" width={24} height={24} />
            <img
              className="dataset-empty-icon-dark"
              src={datasetIconDark}
              alt=""
              width={24}
              height={24}
            />
            <span id="dataset-empty-title">尚未创建知识库</span>
            <Plus className="dataset-empty-add" size={24} aria-hidden="true" />
          </button>
        ) : noResults ? (
          <p className="panel empty-text">没有匹配的知识库</p>
        ) : view === "list" ? (
          <DatasetTable>{groups.map(groupContent)}</DatasetTable>
        ) : (
          groups.map(groupContent)
        )}
      </div>
      {!readOnly && action && (
        <DatasetDialog
          action={action}
          catalog={catalog}
          token={token}
          close={close}
          finish={finish}
          onError={onError}
          modelsHref={modelsHref}
        />
      )}
    </main>
  );
}
