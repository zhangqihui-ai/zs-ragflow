import { DocumentArtifactPanel } from "./document-artifacts";
import { WorkspaceReadOnly } from "../../../web/src/hooks/use-workspace-read-only";
import { loadWorkspaces, readSharedWorkspace, teamsEndpoint } from "../workspace-api";
import { QueryClient, QueryClientProvider, useQuery } from "@tanstack/react-query";
import dayjs from "dayjs";
import "dayjs/locale/ar";
import "dayjs/locale/tr";
import "dayjs/locale/uz";
import "dayjs/locale/zh-cn";
import advancedFormat from "dayjs/plugin/advancedFormat";
import customParseFormat from "dayjs/plugin/customParseFormat";
import localeData from "dayjs/plugin/localeData";
import weekOfYear from "dayjs/plugin/weekOfYear";
import weekYear from "dayjs/plugin/weekYear";
import weekday from "dayjs/plugin/weekday";
import { Component, lazy, Suspense, useEffect, useRef, type PropsWithChildren } from "react";
import { createRoot } from "react-dom/client";
import {
  Link,
  MemoryRouter,
  Navigate,
  Route,
  Routes,
  useLocation,
  useNavigate,
  useParams,
} from "react-router";
import { ThemeProvider, useTheme } from "@/components/theme-provider";
import { Toaster as Sonner } from "@/components/ui/sonner";
import { Toaster } from "@/components/ui/toaster";
import { TooltipProvider } from "@/components/ui/tooltip";
import { ThemeEnum } from "@/constants/common";
import { initLanguage } from "@/locales/config";
import { fetchBillingStatus } from "@/ee/services/billingStatus";
import { useGetKnowledgeSearchParams } from "@/hooks/route-hook";
import { useFetchKnowledgeBaseConfiguration } from "@/hooks/use-knowledge-request";
import { dataSourceDetail, defaultSettingsPath, isSettingsRoute, settingsPath } from "./routes";
import {
  datasetConfigPath,
  datasetFilesPath,
  isDatasetContentRoute,
  originalDatasetFilesPath,
  parsedChunksPath,
} from "../dataset-routes";
import { FrameReady } from "./frame-ready";
import { KnowledgeCompilationTabs } from "./knowledge-compilation-tabs";
import {
  chatDetailPath,
  chatSharePath,
  chatsPath,
  chatWidgetPath,
  isPublicWorkspaceRoute,
  searchDetailPath,
  searchesPath,
  searchSharePath,
} from "../library-routes";
import {
  sourcesPath,
  externalPath,
  databasesPath,
  oldSourcesPath,
  sourceRedirect,
  libraryPage,
  memoriesPath,
  memoryMessagesPath,
  memorySettingsPath,
  skillsPath,
} from "../library-routes";
import {
  agentDetailPath,
  agentExplorePath,
  agentListPath,
  agentLogsPath,
  agentsPath,
  agentSharePath,
  agentTemplatesPath,
  builtinCompilationEditorPath,
  builtinPipelinePath,
  compilationEditorPath,
  compilationOperatorsHref,
  compilerCategory,
  dataflowResultPath,
  knowledgeCompilationCategory,
  knowledgeCompilationPath,
  pipelineCategory,
  pipelinesHref,
} from "../library-routes";
import { ApiError, clearSession, loginUrl, readSession } from "../session";
import "@legacy/tailwind.css";
import "@/global.less";
import "./settings-theme.css";
import "../form-controls.css";

const Model = lazy(() => import("@/pages/user-setting/setting-model"));
const Chats = lazy(() => import("@/pages/next-chats"));
const Chat = lazy(() => import("@/pages/next-chats/chat"));
const ChatShare = lazy(() => import("@/pages/next-chats/share"));
const ChatWidget = lazy(() => import("@/pages/next-chats/widget"));
const Searches = lazy(() => import("@/pages/next-searches"));
const SearchDetail = lazy(() => import("@/pages/next-search"));
const SearchShare = lazy(() => import("@/pages/next-search/share"));
const loadAgents = () => import("@/pages/agents");
const Agents = lazy(loadAgents);
const Agent = lazy(() => import("@/pages/agent"));
const AgentExplore = lazy(() => import("@/pages/agent/explore"));
const AgentTemplates = lazy(() => import("@/pages/agents/agent-templates"));
const AgentLogs = lazy(() => import("@/pages/agents/agent-log-page"));
const AgentShare = lazy(() => import("@/pages/agent/share"));

function KnowledgeCompilationView() {
  const { pathname, search } = useLocation();
  const category = knowledgeCompilationCategory(pathname, search) ?? pipelineCategory;
  const compiler = category === compilerCategory;
  return (
    <div
      className={compiler ? "library-page compilation-list" : "library-page"}
      data-agent-standalone="true"
    >
      <KnowledgeCompilationTabs activeCategory={category} />
      <Agents />
    </div>
  );
}

function AgentsView() {
  const { search } = useLocation();
  const category = new URLSearchParams(search).get("canvas_category");
  if (category === pipelineCategory) {
    return <Navigate to={pipelinesHref} replace />;
  }
  if (category === compilerCategory) {
    return <Navigate to={compilationOperatorsHref} replace />;
  }
  return (
    <div className="library-page">
      <Agents />
    </div>
  );
}
const CompilationEditor = lazy(
  () => import("@/pages/user-setting/compilation-templates/edit-next"),
);
const BuiltinCompilationEditor = lazy(() => import("./builtin-compilation-editor"));
const BuiltinPipeline = lazy(() => import("@/pages/builtin-pipeline"));
const DataflowResult = lazy(() => import("@/pages/dataflow-result"));
const KnowledgeSources = lazy(() => import("../knowledge-sources"));
const Skills = lazy(() => import("@/pages/skills"));
const Memories = lazy(() => import("@/pages/memories"));
const Memory = lazy(() => import("@/pages/memory"));
const MemoryMessages = lazy(() => import("@/pages/memory/memory-message"));
const MemorySettings = lazy(() => import("@/pages/memory/memory-setting"));
const DataSourceDetail = lazy(
  () => import("@/pages/user-setting/data-source/data-source-detail-page"),
);
const ChatChannel = lazy(() => import("@/pages/user-setting/chat-channel"));
const Mcp = lazy(() => import("@/pages/user-setting/mcp"));
const Team = lazy(() => import("./enterprise-workspaces"));
const Profile = lazy(() => import("@/pages/user-setting/profile"));
const Api = lazy(() => import("@/pages/user-setting/setting-api"));
const DatasetLayout = lazy(() =>
  import("./dataset-layout").then((module) => ({ default: module.DatasetLayout })),
);
const DatasetDocuments = lazy(() => import("@/pages/dataset/dataset"));
const DatasetConfiguration = lazy(() => import("@/pages/dataset/setting"));
const DatasetRetrieval = lazy(() => import("@/pages/dataset/testing"));
const DatasetLogs = lazy(() => import("@/pages/dataset/dataset-overview"));
const DatasetArtifacts = lazy(() => import("@/pages/dataset/compilation"));
const DatasetGraph = lazy(() => import("@/pages/dataset/knowledge-graph"));

function DatasetArtifactsView({ originalGraph = false }: { originalGraph?: boolean }) {
  const { id = "" } = useParams();
  return (
    <div className="dataset-artifacts dataset-artifacts-view">
      {originalGraph && (
        <div className="dataset-artifacts-tools">
          <Link to={`/dataset/compilation/${encodeURIComponent(id)}`}>返回 Artifacts</Link>
        </div>
      )}
      <div className={originalGraph ? "dataset-original-graph" : "dataset-artifacts"}>
        {originalGraph ? <DatasetGraph /> : <DatasetArtifacts />}
      </div>
      <FrameReady />
    </div>
  );
}
const ParsedChunks = lazy(
  () => import("@/pages/chunk/parsed-result/add-knowledge/components/knowledge-chunk"),
);
const ChunkResult = lazy(() => import("@/pages/chunk/chunk-result"));
const ResultView = lazy(() => import("@/pages/chunk/result-view"));
const DocumentViewer = lazy(() => import("@/pages/document-viewer"));

function onChunkFocusChange(focused: boolean) {
  window.parent.postMessage({ type: "zs-chunk-focus", focused }, location.origin);
}

function ParsedChunksView() {
  const { knowledgeId, documentId } = useGetKnowledgeSearchParams();
  const {
    data: { id, name },
  } = useFetchKnowledgeBaseConfiguration();
  useEffect(() => {
    if (id) window.parent.postMessage({ type: "zs-dataset-title", id, name }, location.origin);
  }, [id, name]);
  return (
    <div className="knowledge-parser">
      <ParsedChunks
        key={knowledgeId + "/" + documentId}
        artifactPanel={DocumentArtifactPanel}
        onFocusChange={onChunkFocusChange}
      />
    </div>
  );
}

dayjs.extend(customParseFormat);
dayjs.extend(advancedFormat);
dayjs.extend(weekday);
dayjs.extend(localeData);
dayjs.extend(weekOfYear);
dayjs.extend(weekYear);

const publicWorkspace = isPublicWorkspaceRoute(location.pathname.replace(/\/+$/, ""));
const requested = publicWorkspace
  ? location.pathname + location.search
  : (new URLSearchParams(location.search).get("path") ?? "");
const path = requested.split("?")[0];
const initialPath =
  publicWorkspace ||
  (isSettingsRoute(path) && path !== settingsPath) ||
  isDatasetContentRoute(path) ||
  libraryPage(path)
    ? requested
    : defaultSettingsPath;
if (
  !publicWorkspace &&
  (path === knowledgeCompilationPath || path === agentsPath || path === agentListPath)
) {
  void loadAgents();
}

const client = new QueryClient({
  defaultOptions: { queries: { refetchOnWindowFocus: false, retry: 2 } },
});

function SyncShell() {
  const { setTheme } = useTheme();
  const route = useLocation();
  const navigate = useNavigate();
  const currentPathRef = useRef(route.pathname + route.search);
  currentPathRef.current = route.pathname + route.search;

  useEffect(() => {
    const root = window.parent.document.documentElement;
    const apply = () =>
      setTheme(root.dataset.theme === "dark" ? ThemeEnum.Dark : ThemeEnum.Light, false);
    apply();
    const observer = new MutationObserver(apply);
    observer.observe(root, { attributeFilter: ["data-theme"] });
    return () => observer.disconnect();
  }, [setTheme]);

  useEffect(() => {
    function onParentNavigate(event: MessageEvent) {
      if (
        event.origin !== location.origin ||
        event.source !== window.parent ||
        event.data?.type !== "zs-navigate" ||
        typeof event.data.path !== "string"
      ) {
        return;
      }
      if (event.data.path !== currentPathRef.current) {
        navigate(event.data.path, { replace: true });
      }
    }
    window.addEventListener("message", onParentNavigate);
    return () => window.removeEventListener("message", onParentNavigate);
  }, [navigate]);

  useEffect(() => {
    if (sourceRedirect(route.pathname) || route.pathname === dataSourceDetail) return;
    if (
      isSettingsRoute(route.pathname) ||
      isDatasetContentRoute(route.pathname) ||
      libraryPage(route.pathname)
    ) {
      window.parent.postMessage(
        { type: "zs-workspace-route", path: route.pathname + route.search },
        location.origin,
      );
    }
  }, [route.pathname, route.search]);

  return null;
}

function WorkspaceAccess({ children }: PropsWithChildren) {
  const { pathname } = useLocation();
  const shared = !publicWorkspace ? readSharedWorkspace() : undefined;
  const { data, isError, error } = useQuery({
    queryKey: [teamsEndpoint],
    enabled: !publicWorkspace,
    initialData: shared?.data,
    initialDataUpdatedAt: shared?.updatedAt,
    staleTime: 30_000,
    queryFn: ({ signal }) => loadWorkspaces(signal),
    refetchOnWindowFocus: true,
    retry: (count, err) => !(err instanceof ApiError && err.status === 401) && count < 2,
  });
  useEffect(() => {
    if (error instanceof ApiError && error.status === 401) {
      const token = readSession();
      if (token) clearSession(token);
      window.parent.location.replace(loginUrl(true, window.parent.location));
    }
  }, [error]);
  const role = data?.teams.find((team) => team.id === data.current_id)?.role;
  const viewer = role === "viewer";
  useEffect(() => {
    document.documentElement.toggleAttribute("data-viewer", viewer);
  }, [viewer]);
  if (publicWorkspace) return children;
  if (isError || (data && !role && pathname !== settingsPath + "/team")) return <FrameError />;
  if (!data) return null;
  const management = pathname === settingsPath + "/model" || pathname === settingsPath + "/mcp";
  if (
    (management && role !== "owner" && role !== "admin") ||
    (viewer &&
      (pathname.startsWith("/dataset/configuration/") ||
        pathname.startsWith("/memory/memory-setting/") ||
        pathname === dataSourceDetail ||
        pathname.startsWith(externalPath) ||
        pathname.startsWith(databasesPath) ||
        pathname === agentTemplatesPath ||
        pathname === compilationEditorPath ||
        (pathname.startsWith(settingsPath + "/") &&
          ![settingsPath + "/team", settingsPath + "/profile"].includes(pathname))))
  ) {
    return (
      <>
        <p className="settings-loading">当前角色无权管理此页面。</p>
        <FrameReady />
      </>
    );
  }
  return (
    <WorkspaceReadOnly.Provider key={data.current_id} value={viewer}>
      {children}
    </WorkspaceReadOnly.Provider>
  );
}

function NonDatasetLayoutReady() {
  const { pathname } = useLocation();
  return pathname.startsWith("/dataset/") ? null : <FrameReady />;
}

function FrameError() {
  return (
    <>
      <p className="settings-loading" role="alert">
        加载页面失败。<button onClick={() => location.reload()}>重试</button>
      </p>
      <FrameReady />
    </>
  );
}

class FrameErrorBoundary extends Component<PropsWithChildren, { failed: boolean }> {
  state = { failed: false };

  static getDerivedStateFromError() {
    return { failed: true };
  }

  render() {
    return this.state.failed ? <FrameError /> : this.props.children;
  }
}

if (!publicWorkspace && !readSession()) {
  window.parent.location.replace(loginUrl(false, window.parent.location));
} else {
  const root = createRoot(document.getElementById("root")!);
  void initLanguage()
    .then(() => (publicWorkspace ? undefined : fetchBillingStatus()))
    .then(() => {
      root.render(
        <TooltipProvider>
          <QueryClientProvider client={client}>
            <ThemeProvider storageKey="zs-rag-settings-theme">
              <MemoryRouter
                initialEntries={
                  path === dataSourceDetail || path.endsWith("/detail")
                    ? [path.startsWith(databasesPath) ? databasesPath : externalPath, initialPath]
                    : [initialPath]
                }
              >
                {!publicWorkspace && <SyncShell />}
                <FrameErrorBoundary>
                  <Suspense fallback={null}>
                    <WorkspaceAccess>
                      <Routes>
                        <Route
                          path={knowledgeCompilationPath}
                          element={<KnowledgeCompilationView />}
                        />
                        <Route path={agentsPath} element={<AgentsView />} />
                        <Route path={agentListPath} element={<AgentsView />} />
                        <Route
                          path={agentDetailPath}
                          element={
                            <div className="library-page agent-workspace">
                              <Agent />
                            </div>
                          }
                        />
                        <Route
                          path={agentExplorePath}
                          element={
                            <div className="library-page">
                              <AgentExplore />
                            </div>
                          }
                        />
                        <Route
                          path={agentTemplatesPath}
                          element={
                            <div className="library-page">
                              <AgentTemplates />
                            </div>
                          }
                        />
                        <Route
                          path={agentLogsPath}
                          element={
                            <div className="library-page">
                              <AgentLogs />
                            </div>
                          }
                        />
                        <Route
                          path={builtinCompilationEditorPath + "/:templateId"}
                          element={
                            <div className="library-page">
                              <BuiltinCompilationEditor />
                            </div>
                          }
                        />
                        <Route
                          path={compilationEditorPath + "/:id?"}
                          element={
                            <div className="library-page">
                              <CompilationEditor />
                            </div>
                          }
                        />
                        <Route
                          path={builtinPipelinePath}
                          element={
                            <div className="library-page">
                              <BuiltinPipeline />
                            </div>
                          }
                        />
                        <Route
                          path={dataflowResultPath}
                          element={
                            <div className="library-page">
                              <DataflowResult />
                            </div>
                          }
                        />
                        {publicWorkspace && (
                          <Route path={agentSharePath} element={<AgentShare />} />
                        )}
                        <Route
                          path={chatsPath}
                          element={
                            <div className="library-page">
                              <Chats />
                            </div>
                          }
                        />
                        <Route
                          path={chatDetailPath}
                          element={
                            <div className="library-page chat-workspace">
                              <Chat />
                            </div>
                          }
                        />
                        <Route
                          path={searchesPath}
                          element={
                            <div className="library-page">
                              <Searches />
                            </div>
                          }
                        />
                        <Route
                          path={searchDetailPath}
                          element={
                            <div className="library-page search-workspace">
                              <SearchDetail />
                            </div>
                          }
                        />
                        {publicWorkspace && (
                          <Route path={searchSharePath} element={<SearchShare />} />
                        )}
                        {publicWorkspace && <Route path={chatSharePath} element={<ChatShare />} />}
                        {publicWorkspace && (
                          <Route path={chatWidgetPath} element={<ChatWidget />} />
                        )}
                        {[sourcesPath + "/*", "/files", oldSourcesPath, dataSourceDetail].map(
                          (route) => (
                            <Route key={route} path={route} element={<KnowledgeSources />} />
                          ),
                        )}
                        {[externalPath, databasesPath].map((base) => (
                          <Route
                            key={base}
                            path={base + "/detail"}
                            element={
                              <div className="settings-scroll-content">
                                <DataSourceDetail />
                              </div>
                            }
                          />
                        ))}
                        <Route
                          path={skillsPath}
                          element={
                            <div className="library-page">
                              <Skills />
                            </div>
                          }
                        />
                        <Route
                          path={memoriesPath}
                          element={
                            <div className="library-page">
                              <Memories />
                            </div>
                          }
                        />
                        <Route
                          element={
                            <div className="library-page memory-detail">
                              <Memory />
                            </div>
                          }
                        >
                          <Route path={memoryMessagesPath} element={<MemoryMessages />} />
                          <Route path={memorySettingsPath} element={<MemorySettings />} />
                        </Route>
                        <Route
                          path={settingsPath + "/model"}
                          element={
                            <div className="settings-model-content h-full">
                              <Model />
                            </div>
                          }
                        />
                        <Route
                          path={settingsPath + "/chat-channel"}
                          element={
                            <div className="settings-page-content settings-chat-channel-content">
                              <ChatChannel />
                            </div>
                          }
                        />
                        <Route
                          path={settingsPath + "/mcp"}
                          element={
                            <div className="settings-mcp-content h-full">
                              <Mcp />
                            </div>
                          }
                        />
                        <Route path={settingsPath + "/team"} element={<Team />} />
                        <Route
                          path={settingsPath + "/profile"}
                          element={
                            <div className="settings-page-content settings-profile-content">
                              <Profile />
                            </div>
                          }
                        />
                        <Route
                          path={settingsPath + "/api"}
                          element={
                            <div className="settings-page-content settings-api-content">
                              <Api />
                            </div>
                          }
                        />
                        <Route element={<DatasetLayout />}>
                          <Route path={datasetFilesPath} element={<DatasetDocuments />} />
                          <Route path={originalDatasetFilesPath} element={<DatasetDocuments />} />
                          <Route
                            path={datasetConfigPath}
                            element={
                              <>
                                <div className="dataset-configuration">
                                  <DatasetConfiguration />
                                </div>
                                <FrameReady />
                              </>
                            }
                          />
                          <Route
                            path="/dataset/retrieval/:id"
                            element={
                              <>
                                <div className="dataset-retrieval">
                                  <DatasetRetrieval />
                                </div>
                                <FrameReady />
                              </>
                            }
                          />
                          <Route
                            path="/dataset/logs/:id"
                            element={
                              <>
                                <DatasetLogs />
                                <FrameReady />
                              </>
                            }
                          />
                          <Route
                            path="/dataset/compilation/:id"
                            element={<DatasetArtifactsView />}
                          />
                          <Route
                            path="/dataset/knowledge-graph/:id"
                            element={<DatasetArtifactsView originalGraph />}
                          />
                        </Route>
                        <Route path={parsedChunksPath} element={<ParsedChunksView />} />
                        <Route path="/chunk/chunk/:id" element={<ChunkResult />} />
                        <Route path="/chunk/result/:id" element={<ResultView />} />
                        <Route path="/document/:id" element={<DocumentViewer />} />
                      </Routes>
                    </WorkspaceAccess>
                    {!publicWorkspace && <NonDatasetLayoutReady />}
                  </Suspense>
                </FrameErrorBoundary>
                <Sonner position="top-right" expand closeButton />
                <Toaster />
              </MemoryRouter>
            </ThemeProvider>
          </QueryClientProvider>
        </TooltipProvider>,
      );
    })
    .catch(() => {
      root.render(<FrameError />);
    });
}
