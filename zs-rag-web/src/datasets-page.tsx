import { ChevronLeft, ChevronRight, LayoutGrid, List, Plus, RefreshCw, Search } from "lucide-react";
import { useCallback, useEffect, useRef, useState } from "react";
import datasetIcon from "../../web/src/assets/svg/home-icon/datasets-bri.svg";
import datasetIconDark from "../../web/src/assets/svg/home-icon/datasets.svg";
import { accountName, type AccountProfile } from "./account-avatar";
import { DatasetDialog, type DatasetAction, type ParserCatalog } from "./dataset-dialog";
import { ResourceAclDialog } from "./resource-acl-dialog";
import {
  builtinParsers,
  listDatasets,
  listOwners,
  pipelines,
  type BuiltinParser,
  type DatasetOwner,
  type DatasetRow,
  type Pipeline,
} from "./datasets-api";
import { DatasetViews, type DatasetView } from "./dataset-views";
import { api, ApiError, clearSession, loginUrl, readSession } from "./session";

const cardPageSizes = [20, 50, 100];
const defaultCardPageSize = 50;
const listPageSize = 10;
const number = new Intl.NumberFormat("zh-CN");

function initialFilters() {
  const params = new URLSearchParams(window.location.search);
  const page = Number(params.get("page"));
  const requestedSize = Number(params.get("page_size"));
  const hasCardPageSize = cardPageSizes.includes(requestedSize);
  return {
    page: hasCardPageSize && Number.isSafeInteger(page) && page > 0 ? page : 1,
    cardPageSize: hasCardPageSize ? requestedSize : defaultCardPageSize,
    keywords: params.get("keywords") ?? "",
    owners: params.get("owner_ids")?.split(",").filter(Boolean) ?? [],
    create: params.get("isCreate") === "true",
  };
}

export function DatasetsPage({
  readOnly,
  active,
  profile,
  workspaceName,
  detailHref,
  onOpen,
  modelsHref,
}: {
  readOnly: boolean;
  active: boolean;
  profile: AccountProfile | null | undefined;
  workspaceName?: string;
  detailHref: (id: string) => string;
  onOpen: (href: string) => void;
  modelsHref: string;
}) {
  const [token] = useState(readSession);
  const [initial] = useState(initialFilters);
  const [page, setPage] = useState(initial.page);
  const [view, setView] = useState<DatasetView>("cards");
  const [cardPageSize, setCardPageSize] = useState(initial.cardPageSize);
  const pageSize = view === "cards" ? cardPageSize : listPageSize;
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
  const [result, setResult] = useState<{
    query: string;
    rows: DatasetRow[];
    total: number;
    error: string;
  }>();
  const wasActive = useRef(active);
  const query = new URLSearchParams({ page: String(page), page_size: String(pageSize) });
  if (search.trim()) query.set("keywords", search.trim());
  if (owners.length) query.set("owner_ids", owners.join(","));
  const queryString = query.toString();
  const displayed = result?.query === queryString ? result : undefined;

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
      setPage(1);
    }, 400);
    return () => window.clearTimeout(timeout);
  }, [keywords, search]);

  useEffect(() => {
    if (!token) return;
    const controller = new AbortController();
    listDatasets(new URLSearchParams(queryString), token, controller.signal)
      .then((response) => {
        if (controller.signal.aborted) return;
        const rows = response.data ?? [];
        const total = response.total_datasets ?? rows.length;
        const last = Math.max(1, Math.ceil(total / pageSize));
        if (page > last) setPage(last);
        else setResult({ query: queryString, rows, total, error: "" });
      })
      .catch((reason) => {
        if (!controller.signal.aborted)
          setResult({ query: queryString, rows: [], total: 0, error: onError(reason) });
      });
    return () => controller.abort();
  }, [token, queryString, page, pageSize, revision, onError]);

  useEffect(() => {
    if (!active || !token) return;
    const params = new URLSearchParams(queryString);
    if (new URLSearchParams(location.search).get("isCreate") === "true")
      params.set("isCreate", "true");
    history.replaceState(history.state, "", location.pathname + "?" + params);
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
    setPage(1);
  }

  function changeView(next: DatasetView) {
    if (next === view) return;
    setView(next);
    setPage(1);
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

  const pageCount = Math.max(1, Math.ceil((displayed?.total ?? 0) / pageSize));
  const isEmpty =
    displayed?.total === 0 && !displayed.error && !search.trim() && owners.length === 0;
  const userID = profile?.id;
  const username = accountName(profile ?? undefined);
  const personalTitle = view === "cards" && userID && !isEmpty ? `${username} 个人知识库` : "";
  const isPersonalDataset = (dataset: DatasetRow) =>
    dataset.created_by === userID && dataset.permission !== "team";
  const groups =
    view === "cards" && userID && displayed
      ? [
          {
            key: "personal",
            title: personalTitle,
            rows: displayed.rows.filter(isPersonalDataset),
          },
          {
            key: "team",
            title: workspaceName ? `${workspaceName}知识库` : "团队知识库",
            rows: displayed.rows.filter((dataset) => !isPersonalDataset(dataset)),
          },
        ]
      : null;
  return (
    <main
      className="dashboard datasets-page"
      aria-busy={!displayed}
      data-empty={isEmpty}
      data-view={view}
    >
      <div className="dataset-controls">
        {personalTitle && (
          <h2
            className="dataset-personal-heading"
            id="dataset-group-personal"
            title={personalTitle}
          >
            {personalTitle}
          </h2>
        )}
        <div className="dataset-control-actions">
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
              {!ownerError && !ownerOptions.length && (
                <p className="dataset-hint">暂无所有者选项</p>
              )}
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
            <button
              type="button"
              aria-pressed={view === "cards"}
              onClick={() => changeView("cards")}
            >
              <LayoutGrid size={14} />
              卡片视图
            </button>
            <button type="button" aria-pressed={view === "list"} onClick={() => changeView("list")}>
              <List size={14} />
              列表视图
            </button>
          </div>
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
        {!displayed ? null : displayed.error ? (
          <div className="panel empty-text" role="alert">
            {displayed.error}{" "}
            <button className="button" onClick={reload}>
              重试
            </button>
          </div>
        ) : isEmpty && readOnly ? (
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
        ) : displayed.rows.length === 0 ? (
          <p className="panel empty-text">没有匹配的知识库</p>
        ) : view === "list" ? (
          <DatasetViews
            view="list"
            rows={displayed.rows}
            catalog={catalog}
            offset={(page - 1) * pageSize}
            detailHref={detailHref}
            onOpen={onOpen}
            onAction={readOnly ? undefined : setAction}
          />
        ) : profile !== undefined &&
          (catalog || !displayed.rows.some((dataset) => dataset.pipeline_id)) ? (
          groups ? (
            groups.map(({ key, title, rows }) => (
              <section className="dataset-group" key={key} aria-labelledby={`dataset-group-${key}`}>
                {key === "team" && (
                  <h2 id="dataset-group-team" title={title}>
                    {title}
                  </h2>
                )}
                {rows.length > 0 ? (
                  <DatasetViews
                    view="cards"
                    rows={rows}
                    catalog={catalog}
                    offset={0}
                    detailHref={detailHref}
                    onOpen={onOpen}
                    onAction={readOnly ? undefined : setAction}
                  />
                ) : (
                  <p className="dataset-hint">本页暂无知识库</p>
                )}
              </section>
            ))
          ) : (
            <DatasetViews
              view="cards"
              rows={displayed.rows}
              catalog={catalog}
              offset={0}
              detailHref={detailHref}
              onOpen={onOpen}
              onAction={readOnly ? undefined : setAction}
            />
          )
        ) : null}
      </div>
      {displayed && !displayed.error && displayed.total > 0 && (
        <footer className="dataset-pagination">
          <span>总共 {number.format(displayed.total)} 条</span>
          <button
            type="button"
            className="icon-button"
            aria-label="上一页"
            disabled={page <= 1}
            onClick={() => setPage(page - 1)}
          >
            <ChevronLeft size={16} />
          </button>
          <form
            onSubmit={(event) => {
              event.preventDefault();
              const target = Number(new FormData(event.currentTarget).get("page"));
              if (Number.isSafeInteger(target) && target > 0 && target <= pageCount)
                setPage(target);
            }}
          >
            <input
              aria-label="跳转页码"
              key={page}
              name="page"
              type="number"
              min="1"
              max={pageCount}
              defaultValue={page}
              required
            />
            {pageCount > 1 && <span> / {pageCount}</span>}
          </form>
          <button
            type="button"
            className="icon-button"
            aria-label="下一页"
            disabled={page >= pageCount}
            onClick={() => setPage(page + 1)}
          >
            <ChevronRight size={16} />
          </button>
          {view === "cards" ? (
            <select
              className="button"
              aria-label="每页条数"
              value={pageSize}
              onChange={(event) => {
                setCardPageSize(Number(event.target.value));
                setPage(1);
              }}
            >
              {cardPageSizes.map((size) => (
                <option key={size} value={size}>
                  {size}条/页
                </option>
              ))}
            </select>
          ) : (
            <span>{pageSize}条/页</span>
          )}
        </footer>
      )}
      {!readOnly && action && action.kind === "permissions" && (
        <ResourceAclDialog
          resourceKind="dataset"
          resourceId={action.dataset.id}
          resourceName={action.dataset.name}
          onClose={close}
        />
      )}
      {!readOnly && action && action.kind !== "permissions" && (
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
