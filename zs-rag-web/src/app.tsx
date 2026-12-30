import {
  ArrowRight,
  BookOpen,
  Bot,
  Box,
  Brain,
  Info,
  FileText,
  FolderOpen,
  LayoutDashboard,
  MessageCircle,
  MessagesSquare,
  PanelLeft,
  Plug,
  RefreshCw,
  Search,
  Settings,
  ShieldCheck,
  LogOut,
  Users,
  Workflow,
} from "lucide-react";
import {
  useCallback,
  useEffect,
  useRef,
  useState,
  type MouseEvent,
  type ReactNode,
  type RefObject,
} from "react";
import { AccountAvatar, accountName, type AccountProfile } from "./account-avatar";
import { EnterpriseGate, PlatformPage, ManagementBanner } from "./platform";
import { DashboardContent } from "./dashboard";
import { DatasetContentShell } from "./dataset-content-shell";
import {
  agentListPath,
  agentsPath,
  chatsPath,
  filesPath,
  knowledgeCompilationHref,
  libraryPage,
  memoriesPath,
  searchesPath,
  skillsPath,
} from "./library-routes";
import {
  datasetFiles,
  isDatasetContentRoute,
  isDatasetLayoutRoute,
  parsedChunksPath,
} from "./dataset-routes";
import { DatasetsPage } from "./datasets-page";
import { SettingsShell } from "./settings/shell";
import {
  defaultSettingsPath,
  isSettingsRoute,
  managementPage,
  managementPages,
  settingsPath,
} from "./settings/routes";
import { isWorkspaceRoute } from "./settings/workspace-frame";
import { ThemeControl } from "./theme-control";
import { WorkspaceTeamControl } from "./workspace-team-control";
import {
  loadWorkspaces,
  publishSharedWorkspace,
  type Workspace,
  type WorkspaceTeams,
} from "./workspace-api";
import { useDashboard, type Metric, type Period } from "./dashboard-data";
import { api, LoginPath, readSession } from "./session";

const home = { label: "工作台", icon: LayoutDashboard, href: "/" };
const datasets = { label: "知识库", icon: BookOpen, href: "/datasets" };
const settings = { label: "账户设置", icon: Settings, href: defaultSettingsPath };
const platformItem = { label: "平台管理", icon: ShieldCheck, href: "/?platform=teams" };
const managementIcons = { model: Box, mcp: Plug, team: Users };
const groups = [
  {
    label: "知识空间",
    items: [
      { label: "知识源", icon: FolderOpen, href: filesPath },
      datasets,
      { label: "知识编译", icon: Workflow, href: knowledgeCompilationHref },
    ],
  },
  {
    label: "智能应用",
    items: [
      { label: "聊天", icon: MessagesSquare, href: chatsPath },
      { label: "搜索", icon: Search, href: searchesPath },
      { label: "智能体", icon: Bot, href: agentsPath },
      { label: "记忆", icon: Brain, href: memoriesPath },
    ],
  },
  {
    label: "管理",
    items: managementPages.map(({ id, label }) => ({
      label,
      icon: managementIcons[id],
      href: settingsPath + "/" + id,
    })),
  },
];

type Destination = { label: string; icon: typeof BookOpen; href: string };

function isInAppPath(path: string) {
  const normalized = path.replace(/\/+$/, "");
  return !normalized || normalized === "/datasets" || isWorkspaceRoute(normalized);
}

function NavLink({
  item,
  children,
  active,
}: {
  item: Destination;
  children?: ReactNode;
  active?: boolean;
}) {
  const Icon = item.icon;
  return (
    <a className="nav-link" href={item.href} aria-current={active ? "page" : undefined}>
      <Icon size={16} />
      <span>{item.label}</span>
      {children}
    </a>
  );
}

function useAccountProfile(hasSession: boolean) {
  const [profile, setProfile] = useState<AccountProfile | null>();

  useEffect(() => {
    const token = hasSession ? readSession() : undefined;
    if (!token) {
      setProfile(undefined);
      return;
    }
    let controller: AbortController;
    function refreshProfile() {
      controller?.abort();
      const request = new AbortController();
      controller = request;
      api<AccountProfile>("/api/v1/users/me", { signal: request.signal }, token)
        .then((user) => {
          if (!request.signal.aborted) setProfile(user);
        })
        .catch(() => {
          if (!request.signal.aborted) setProfile((current) => current ?? null);
        });
    }
    function handleProfileUpdate(event: MessageEvent) {
      if (event.origin === location.origin && event.data?.type === "zs-account-profile-updated")
        refreshProfile();
    }

    refreshProfile();
    window.addEventListener("message", handleProfileUpdate);
    return () => {
      controller.abort();
      window.removeEventListener("message", handleProfileUpdate);
    };
  }, [hasSession]);

  return profile;
}

function SidebarAccount({
  hasSession,
  settingsActive,
  profile,
  workspace,
}: {
  hasSession: boolean;
  settingsActive: boolean;
  profile?: AccountProfile;
  workspace?: Workspace;
}) {
  const name = accountName(profile);
  const department =
    workspace?.parent_department_name?.trim() || workspace?.department_name?.trim();
  const subtitle =
    department ||
    (workspace
      ? workspace.role === "owner" || workspace.role === "admin"
        ? "Admin"
        : workspace.role === "viewer"
          ? "Viewer"
          : "Editor"
      : "—");
  return (
    <div className="sidebar-footer">
      <NavLink item={{ ...settings, label: "设置" }} active={settingsActive} />
      <div className="sidebar-account-row">
        <a className="account" href={hasSession ? settingsPath + "/profile" : LoginPath}>
          <AccountAvatar profile={profile} />
          {hasSession ? (
            <span className="account-info">
              <span title={name}>{name}</span>
              <span className="account-role" title={subtitle}>
                {subtitle}
              </span>
            </span>
          ) : (
            <span>登录工作区</span>
          )}
        </a>
        {hasSession && (
          <a className="icon-button" href="/logout" title="退出登录" aria-label="退出登录">
            <LogOut size={15} />
          </a>
        )}
      </div>
    </div>
  );
}

function SearchDialog({
  groups,
  dialogRef,
  datasets,
  navigate,
}: {
  groups: { items: Destination[] }[];
  dialogRef: RefObject<HTMLDialogElement>;
  datasets: Destination[];
  navigate: (href: string) => void;
}) {
  const [query, setQuery] = useState("");
  const startedOnBackdrop = useRef(false);
  const term = query.trim().toLowerCase();
  const results = [home, ...groups.flatMap((group) => group.items), settings, ...datasets].filter(
    (item) => item.label.toLowerCase().includes(term),
  );

  function isBackdrop(event: MouseEvent<HTMLDialogElement>) {
    if (event.target !== event.currentTarget) return false;
    const { left, right, top, bottom } = event.currentTarget.getBoundingClientRect();
    return (
      event.clientX < left || event.clientX > right || event.clientY < top || event.clientY > bottom
    );
  }

  return (
    <dialog
      ref={dialogRef}
      className="search-dialog"
      aria-label="快速搜索"
      onClose={() => setQuery("")}
      onPointerDown={(event) => {
        startedOnBackdrop.current = isBackdrop(event);
      }}
      onClick={(event) => {
        if (startedOnBackdrop.current && isBackdrop(event)) event.currentTarget.close();
        startedOnBackdrop.current = false;
      }}
    >
      <form
        className="search-input"
        onSubmit={(event) => {
          event.preventDefault();
          if (results[0]) navigate(results[0].href);
        }}
      >
        <label className="form-field search-field">
          <Search size={16} />
          <input
            aria-label="搜索页面与最近知识库"
            placeholder="搜索页面与最近知识库…"
            value={query}
            onChange={(event) => setQuery(event.target.value)}
            autoFocus
          />
        </label>
        <button
          className="key"
          type="button"
          aria-label="关闭搜索"
          onClick={() => dialogRef.current?.close()}
        >
          Esc
        </button>
      </form>
      <nav className="search-results" aria-label="搜索结果">
        {results.length ? (
          results.map((item) => (
            <NavLink key={item.href} item={item}>
              <ArrowRight size={14} className="result-arrow" />
            </NavLink>
          ))
        ) : (
          <p className="empty-text" role="status">
            没有匹配的结果
          </p>
        )}
      </nav>
    </dialog>
  );
}

export function App() {
  const [route, setRoute] = useState(() => location.pathname + location.search);
  const pathname = route.split("?", 1)[0];
  const search = route.slice(pathname.length);
  const [workspaceRevision, setWorkspaceRevision] = useState(0);
  const [datasetListRevision, setDatasetListRevision] = useState(0);
  const [keepList, setKeepList] = useState(
    () => location.pathname.replace(/\/+$/, "") === "/datasets",
  );
  const [datasetTitle, setDatasetTitle] = useState<{ id: string; name: string }>();
  const path = pathname.replace(/\/+$/, "");
  const isSettingsPage = isSettingsRoute(path);
  const management = managementPage(path);
  const isDatasetDetail = isDatasetContentRoute(path);
  const library = libraryPage(path, search);
  const isDatasetsPage = path === "/datasets";
  const isParsedChunks = path === parsedChunksPath;
  const chunkDatasetId = isParsedChunks ? new URLSearchParams(search).get("id") : null;
  const showDatasetBreadcrumb = isDatasetLayoutRoute(path) || !!chunkDatasetId;
  const datasetIdSegment = chunkDatasetId
    ? encodeURIComponent(chunkDatasetId)
    : path.slice(path.lastIndexOf("/") + 1);
  const datasetHome = "/dataset/files/" + datasetIdSegment;
  const datasetName =
    datasetTitle && datasetIdSegment === encodeURIComponent(datasetTitle.id)
      ? datasetTitle.name || "详情"
      : "详情";
  const section =
    isDatasetsPage || isDatasetDetail
      ? datasets
      : management
        ? { href: path, label: management.label }
        : isSettingsPage
          ? settings
          : library;
  const libraryDetail =
    library &&
    (library.detail ||
      (path !== agentsPath &&
      path !== agentListPath &&
      path !== library.href &&
      (library.href !== filesPath || path === skillsPath)
        ? library.href === chatsPath
          ? "会话"
          : library.href === searchesPath
            ? "检索"
            : path === skillsPath
              ? "技能"
              : path.startsWith("/memory/memory-setting/")
                ? "配置"
                : "消息"
        : undefined));
  const [metric, setMetric] = useState<Metric>("calls");
  const [period, setPeriod] = useState<Period>("7d");
  const [navOpen, setNavOpen] = useState(false);
  const dialog = useRef<HTMLDialogElement>(null);
  const menuToggle = useRef<HTMLButtonElement>(null);
  const menu = useRef<HTMLElement>(null);
  const [workspace, setWorkspace] = useState<WorkspaceTeams>();
  const [workspaceLoadError, setWorkspaceLoadError] = useState("");
  const { data, refresh, hasSession } = useDashboard(
    period,
    !isDatasetsPage &&
      !isSettingsPage &&
      !isDatasetDetail &&
      !library &&
      Boolean(
        workspace?.current_id &&
        !workspace.must_change_password &&
        !location.search.includes("platform="),
      ),
    workspace?.current_id,
  );
  const accountProfile = useAccountProfile(hasSession);

  const platform = workspace?.platform_admin
    ? new URLSearchParams(location.search).get("platform")
    : null;
  const activeWorkspace = workspace?.teams.find(({ id }) => id === workspace.current_id);
  const workspaceName = activeWorkspace?.name;
  const viewer = activeWorkspace?.role === "viewer";
  const manage = activeWorkspace?.role === "owner" || activeWorkspace?.role === "admin";
  const navigation = groups.map((group) => {
    const items = group.items.filter(
      (item) => manage || ![settingsPath + "/model", settingsPath + "/mcp"].includes(item.href),
    );
    if (group.label === "管理" && workspace?.platform_admin) {
      return { ...group, items: [...items, platformItem] };
    }
    return { ...group, items };
  });
  const loggedIn = data.status === "live";
  const hasData = data.status === "live" || data.status === "demo";

  useEffect(() => {
    if (!hasSession) return;
    const request = new AbortController();
    const refresh = () =>
      loadWorkspaces(request.signal)
        .then((selection) => {
          if (!request.signal.aborted) {
            if (
              workspace &&
              (selection.current_id !== workspace.current_id ||
                selection.management_until !== workspace.management_until ||
                selection.teams.find((t) => t.id === selection.current_id)?.role !==
                  activeWorkspace?.role)
            ) {
              location.replace("/");
              return;
            }
            setWorkspace(selection);
            setWorkspaceLoadError("");
          }
        })
        .catch(() => {
          if (!request.signal.aborted) setWorkspaceLoadError("空间列表加载失败");
        });
    function onWorkspaceUpdate(event: MessageEvent) {
      if (event.origin === location.origin && event.data?.type === "zs-workspace-updated")
        void refresh();
    }
    void refresh();
    window.addEventListener("message", onWorkspaceUpdate);
    window.addEventListener("focus", refresh);
    return () => {
      request.abort();
      window.removeEventListener("message", onWorkspaceUpdate);
      window.removeEventListener("focus", refresh);
    };
  }, [hasSession, workspace?.current_id, workspace?.management_until, activeWorkspace?.role]);

  function navigate(href: string) {
    const next = new URL(href, location.origin);
    if (next.origin !== location.origin || next.hash || !isInAppPath(next.pathname)) {
      window.location.assign(href);
      return;
    }

    const destination = next.pathname + next.search;
    if (destination !== location.pathname + location.search) {
      const nextPath = next.pathname.replace(/\/+$/, "");
      const datasetListPath =
        isDatasetsPage && isDatasetContentRoute(nextPath)
          ? location.pathname + location.search
          : null;
      history.pushState({ datasetListPath }, "", destination);
      if (nextPath === "/datasets") {
        setKeepList(true);
        setDatasetListRevision((revision) => revision + 1);
      } else if (isWorkspaceRoute(nextPath) && !isWorkspaceRoute(path)) {
        setWorkspaceRevision((revision) => revision + 1);
      }
    }
    dialog.current?.close();
    setNavOpen(false);
    setRoute(destination);
  }

  function followWorkspaceLink(event: MouseEvent<HTMLDivElement>) {
    if (
      event.defaultPrevented ||
      event.button !== 0 ||
      event.metaKey ||
      event.ctrlKey ||
      event.shiftKey ||
      event.altKey
    )
      return;
    const anchor = event.target instanceof Element ? event.target.closest("a[href]") : null;
    if (
      !(anchor instanceof HTMLAnchorElement) ||
      anchor.origin !== location.origin ||
      anchor.target ||
      anchor.hash ||
      anchor.hasAttribute("download")
    )
      return;
    if (isDatasetDetail && anchor.pathname === "/datasets" && !anchor.search) {
      event.preventDefault();
      returnToDatasetList();
      return;
    }
    if (!isInAppPath(anchor.pathname)) return;
    event.preventDefault();
    navigate(anchor.href);
  }

  const returnToDatasetList = useCallback(() => {
    if (history.state?.datasetListPath) {
      history.back();
    } else {
      history.pushState(null, "", "/datasets");
      setKeepList(true);
      setRoute("/datasets");
    }
  }, []);

  useEffect(() => {
    function onBack() {
      if (location.pathname.replace(/\/+$/, "") === "/datasets") setKeepList(true);
      setRoute(location.pathname + location.search);
    }
    window.addEventListener("popstate", onBack);
    return () => window.removeEventListener("popstate", onBack);
  }, []);

  function openSearch() {
    dialog.current?.showModal();
  }

  useEffect(() => {
    if (navOpen) menu.current?.querySelector<HTMLAnchorElement>("nav a")?.focus();
  }, [navOpen]);

  useEffect(() => {
    function handleShortcut(event: KeyboardEvent) {
      if ((event.metaKey || event.ctrlKey) && event.key.toLowerCase() === "k") {
        event.preventDefault();
        if (dialog.current?.open) dialog.current.close();
        else openSearch();
      }
      if (event.key === "Escape" && navOpen && !dialog.current?.open) {
        setNavOpen(false);
        menuToggle.current?.focus();
      }
    }
    window.addEventListener("keydown", handleShortcut);
    return () => window.removeEventListener("keydown", handleShortcut);
  }, [navOpen]);

  if (
    hasSession &&
    (!workspace ||
      workspace.must_change_password ||
      (!activeWorkspace && !workspace.platform_admin))
  )
    return <EnterpriseGate workspace={workspace} error={workspaceLoadError} />;
  const onPlatform = workspace?.platform_admin && (platform || !activeWorkspace);
  publishSharedWorkspace(workspace);
  return (
    <div className="app-shell" data-nav-open={navOpen} onClick={followWorkspaceLink}>
      <aside ref={menu} className="sidebar" id="workspace-menu">
        <a href="/" className="workspace">
          <img src="/zs-network-mark.svg" alt="" width={44} height={20} />
          <strong>ZS-RAG</strong>
        </a>
        <nav className="sidebar-nav" aria-label="工作区导航">
          <div className="nav-group primary-nav">
            <button className="nav-link search-trigger" onClick={openSearch}>
              <Search size={16} />
              <span>快速搜索</span>
              <kbd className="key">Ctrl K</kbd>
            </button>
            <NavLink
              item={home}
              active={
                !onPlatform && !isSettingsPage && !isDatasetsPage && !isDatasetDetail && !library
              }
            />
          </div>
          {navigation.map((group) => (
            <div className="nav-group" key={group.label}>
              <h2>{group.label}</h2>
              {group.items.map((item) => (
                <NavLink
                  key={item.href}
                  item={item}
                  active={
                    item === platformItem
                      ? Boolean(onPlatform)
                      : !onPlatform &&
                        (item.href === (library?.href ?? path) ||
                          (isDatasetDetail && item === datasets))
                  }
                />
              ))}
            </div>
          ))}
        </nav>
        <SidebarAccount
          hasSession={hasSession}
          settingsActive={isSettingsPage && !management}
          profile={accountProfile ?? undefined}
          workspace={activeWorkspace}
        />
      </aside>
      <div className="main-shell">
        <header className="toolbar">
          <div className="breadcrumbs">
            <button
              ref={menuToggle}
              className="icon-button mobile-menu"
              aria-label="切换导航菜单"
              aria-expanded={navOpen}
              aria-controls="workspace-menu"
              onClick={() => setNavOpen(!navOpen)}
            >
              <PanelLeft size={17} />
            </button>
            {onPlatform ? (
              <h1>平台管理</h1>
            ) : section ? (
              <nav className="dataset-toolbar-crumb" aria-label="面包屑">
                <a href={home.href}>工作台</a>
                <span aria-hidden="true">/</span>
                {showDatasetBreadcrumb || libraryDetail ? (
                  <>
                    <a href={section.href}>{section.label}</a>
                    <span aria-hidden="true">/</span>
                    {showDatasetBreadcrumb ? (
                      <>
                        <h1 title={datasetName}>
                          <a href={datasetHome}>{datasetName}</a>
                        </h1>
                        {isParsedChunks && (
                          <>
                            <span aria-hidden="true">/</span>
                            <span aria-current="page">切片详情</span>
                          </>
                        )}
                      </>
                    ) : (
                      <h1>{libraryDetail}</h1>
                    )}
                  </>
                ) : (
                  <h1>
                    <a href={section.href}>{library?.title ?? section.label}</a>
                  </h1>
                )}
              </nav>
            ) : (
              <h1>工作台</h1>
            )}
          </div>
          <div className="toolbar-actions">
            <ThemeControl />
            {hasSession && (
              <WorkspaceTeamControl workspace={workspace} loadError={workspaceLoadError} />
            )}
          </div>
        </header>
        {workspace?.management_until ? (
          <ManagementBanner until={workspace.management_until} name={workspaceName} />
        ) : null}
        {onPlatform ? (
          <PlatformPage
            tab={platform || "teams"}
            onTabChange={(nextTab) => navigate("/?platform=" + nextTab)}
          />
        ) : (
          <>
            {keepList && (!hasSession || accountProfile !== undefined) && (
              <div hidden={!isDatasetsPage}>
                <DatasetsPage
                  key={JSON.stringify([
                    datasetListRevision,
                    accountProfile?.id,
                    activeWorkspace?.id,
                  ])}
                  workspaceId={activeWorkspace?.id}
                  active={isDatasetsPage}
                  profile={accountProfile}
                  readOnly={!activeWorkspace || viewer}
                  detailHref={datasetFiles}
                  onOpen={navigate}
                  modelsHref={settingsPath + "/model"}
                />
              </div>
            )}
            {isSettingsPage ? (
              <SettingsShell
                path={route}
                viewer={viewer}
                key={workspaceRevision + String(viewer)}
                onNavigate={setRoute}
              />
            ) : isDatasetDetail || library ? (
              <DatasetContentShell
                path={route}
                key={workspaceRevision}
                title={library?.label ?? "知识库详情"}
                onNavigate={setRoute}
                onDatasetTitle={setDatasetTitle}
              />
            ) : (
              !isDatasetsPage && (
                <main id="dashboard" className="dashboard" aria-busy={data.status === "loading"}>
                  {data.status === "demo" && (
                    <div className="demo-notice">
                      <Info size={15} />
                      <span>当前展示演示数据。</span>
                      <a href={LoginPath}>登录查看工作区</a>
                    </div>
                  )}
                  <div className="overview-bar">
                    <div className="space-summary">
                      <h2>{workspaceName || (hasSession ? "空间概览" : "演示空间")}</h2>
                      {activeWorkspace && (
                        <>
                          <span>企业空间</span>
                          <a href="/user-setting/team">
                            {activeWorkspace.member_count ?? "—"} 位成员
                          </a>
                        </>
                      )}
                    </div>
                    <div className="overview-controls">
                      {loggedIn && (
                        <time className="updated-time" dateTime={data.summary.updated_at}>
                          更新于{" "}
                          {new Date(data.summary.updated_at).toLocaleTimeString("zh-CN", {
                            hour: "2-digit",
                            minute: "2-digit",
                          })}
                        </time>
                      )}
                      <button
                        className="icon-button refresh"
                        title="刷新数据"
                        aria-label="刷新数据"
                        onClick={() => {
                          refresh();
                          if (hasSession)
                            void loadWorkspaces()
                              .then(setWorkspace)
                              .catch(() => setWorkspaceLoadError("空间列表加载失败"));
                        }}
                        disabled={data.status === "loading"}
                      >
                        <RefreshCw size={15} />
                      </button>
                    </div>
                  </div>
                  {hasData ? (
                    <DashboardContent
                      metric={metric}
                      setMetric={setMetric}
                      key={workspace?.current_id}
                      workspace={activeWorkspace}
                      setPeriod={setPeriod}
                      summary={data.summary}
                      datasets={data.datasets}
                      period={period}
                      datasetHref={loggedIn ? datasetFiles : () => datasets.href}
                      datasetsHref={datasets.href}
                      assistantsHref={chatsPath}
                    />
                  ) : data.status === "loading" ? (
                    <div className="dash-loading panel" role="status">
                      正在加载空间统计…
                    </div>
                  ) : (
                    <div className="panel dashboard-feedback" role="status">
                      <MessageCircle size={20} />
                      <p>
                        {data.status === "forbidden"
                          ? "当前账户没有查看工作区统计的权限。"
                          : "工作区数据加载失败，请刷新重试。"}
                      </p>
                      {data.status === "error" && (
                        <button className="button" onClick={refresh}>
                          重试
                        </button>
                      )}
                    </div>
                  )}
                </main>
              )
            )}
          </>
        )}
      </div>
      <SearchDialog
        groups={navigation}
        dialogRef={dialog}
        navigate={navigate}
        datasets={
          loggedIn && data.datasets
            ? data.datasets.map((dataset) => ({
                label: dataset.name || "未命名知识库",
                icon: FileText,
                href: datasetFiles(dataset.id),
              }))
            : []
        }
      />
    </div>
  );
}
