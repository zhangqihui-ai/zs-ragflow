import { dataSourceDetail, settingsPath } from "./settings/routes";

export const sourcesPath = "/knowledge-sources";
export const filesPath = sourcesPath + "/files";
export const externalPath = sourcesPath + "/external";
export const tablesPath = sourcesPath + "/tables";
export const databasesPath = sourcesPath + "/databases";
export const oldSourcesPath = settingsPath + "/data-source";

export function sourceRedirect(path: string) {
  if (path === "/files" || path === sourcesPath) return filesPath;
  if (path === oldSourcesPath) return externalPath;
}

export function isSourcePath(path: string) {
  return (
    Boolean(sourceRedirect(path)) ||
    [
      filesPath,
      skillsPath,
      tablesPath,
      databasesPath,
      externalPath,
      dataSourceDetail,
      externalPath + "/detail",
      databasesPath + "/detail",
    ].includes(path)
  );
}
export const chatsPath = "/chats";
export const chatDetailPath = "/chat/:id";
export const chatSharePath = "/chats/share";
export const chatWidgetPath = "/chats/widget";
export const searchesPath = "/searches";
export const searchDetailPath = "/search/:id";
export const searchSharePath = "/search/share";
export const agentsPath = "/agents";
export const knowledgeCompilationPath = "/knowledge-compilation";
export const pipelineCategory = "dataflow_canvas";
export const compilerCategory = "compilation_template_group";
export const pipelinesHref = knowledgeCompilationPath + "?canvas_category=" + pipelineCategory;
export const compilationOperatorsHref =
  knowledgeCompilationPath + "?canvas_category=" + compilerCategory;
export const knowledgeCompilationHref = knowledgeCompilationPath;
export const agentListPath = "/agent-list";
export const agentTemplatesPath = "/agent-templates";
export const agentDetailPath = "/agent/:id";
export const agentExplorePath = "/agent/:id/explore";
export const agentLogsPath = "/agent-log-page/:id";
export const agentSharePath = "/agent/share";
export const compilationEditorPath = "/compilation-templates/edit-next";
export const builtinCompilationEditorPath = compilationEditorPath + "/builtin";
export const builtinPipelinePath = "/pipeline/:id";
export const dataflowResultPath = "/dataflow-result";

export function isPublicWorkspaceRoute(path: string) {
  return (
    path === chatSharePath ||
    path === chatWidgetPath ||
    path === searchSharePath ||
    path === agentSharePath
  );
}
export const skillsPath = "/files/skills";
export const memoriesPath = "/memories";
export const memoryMessagesPath = "/memory/memory-message/:id";
export const memorySettingsPath = "/memory/memory-setting/:id";

export function knowledgeCompilationCategory(path: string, search = "") {
  if (path.replace(/\/+$/, "") !== knowledgeCompilationPath) return null;
  const params = new URLSearchParams(search);
  return params.get("canvas_category") === compilerCategory ? compilerCategory : pipelineCategory;
}

export function libraryPage(
  path: string,
  search = "",
): { href: string; label: string; title?: string; detail?: string } | undefined {
  if (
    [
      knowledgeCompilationPath,
      agentsPath,
      agentListPath,
      agentTemplatesPath,
      dataflowResultPath,
      compilationEditorPath,
    ].includes(path) ||
    path.startsWith(compilationEditorPath + "/") ||
    (path !== agentSharePath && /^\/agent\/[^/]+(?:\/explore)?$/.test(path)) ||
    /^\/(agent-log-page|pipeline)\/[^/]+$/.test(path)
  ) {
    const detail =
      path === agentTemplatesPath
        ? "模板"
        : path.startsWith(compilationEditorPath)
          ? "编译模板"
          : path.startsWith("/agent-log-page/")
            ? "运行日志"
            : path === dataflowResultPath
              ? "运行结果"
              : path.startsWith("/pipeline/")
                ? "内置管道"
                : path.endsWith("/explore")
                  ? "探索"
                  : path === knowledgeCompilationPath ||
                      path === agentsPath ||
                      path === agentListPath
                    ? undefined
                    : "工作流";
    const params = new URLSearchParams(search);
    const category = params.get("canvas_category") ?? params.get("category");
    if (
      path === knowledgeCompilationPath ||
      category === compilerCategory ||
      path.startsWith(compilationEditorPath) ||
      category === pipelineCategory ||
      path.startsWith("/pipeline/") ||
      path === dataflowResultPath
    ) {
      return { href: knowledgeCompilationHref, label: "知识编译", detail };
    }
    if (path === agentsPath || path === agentListPath) {
      return { href: agentsPath, label: "智能体" };
    }
    return { href: agentsPath, label: "智能体", detail };
  }
  if (path === searchesPath || (path !== searchSharePath && /^\/search\/[^/]+$/.test(path))) {
    return { href: searchesPath, label: "搜索" };
  }
  if (path === chatsPath || /^\/chat\/[^/]+$/.test(path)) return { href: chatsPath, label: "聊天" };
  if (isSourcePath(path)) return { href: filesPath, label: "知识源" };
  if (path === memoriesPath || /^\/memory\/memory-(message|setting)\/[^/]+$/.test(path)) {
    return { href: memoriesPath, label: "记忆" };
  }
}
