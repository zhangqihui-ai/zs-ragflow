// Keep protocol names, URL paths and identifiers such as X-RAGFlow-Workspace intact.
export function platformMessage(text: string) {
  if (typeof text !== "string") return text;
  return text.replace(/(?<![\w./-])RAGFlow(?![\w/]|-SitemapConnector|\.[a-zA-Z])/g, "ZS-RAG平台");
}
