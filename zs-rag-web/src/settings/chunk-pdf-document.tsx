import { useEffect, useState, type ReactNode } from "react";
import { getDocument, GlobalWorkerOptions, type PDFDocumentProxy } from "pdfjs-dist";
import { LoaderCircle } from "lucide-react";
import { getAuthorization } from "./authorization";

export function PdfDocument({
  url,
  children,
}: {
  url: string;
  children: (doc: PDFDocumentProxy) => ReactNode;
}) {
  const [result, setResult] = useState<{ url: string; doc?: PDFDocumentProxy }>();
  useEffect(() => {
    if (!url) return;
    let disposed = false;
    GlobalWorkerOptions.workerSrc = "/pdfjs-dist/chunk-pdf.worker.js";
    const workspace = sessionStorage.getItem("ragflow.activeWorkspace");
    const httpHeaders: Record<string, string> = { Authorization: getAuthorization() };
    if (workspace) httpHeaders["X-RAGFlow-Workspace"] = workspace;
    const task = getDocument({
      url,
      httpHeaders,
      cMapUrl: "/pdfjs-dist/cmaps/",
      cMapPacked: true,
      standardFontDataUrl: "/pdfjs-dist/standard_fonts/",
      // PDF.js requires streaming off to prevent speculative reads past the visible page.
      disableStream: true,
      disableAutoFetch: true,
      rangeChunkSize: 256 * 1024,
    });
    task.promise.then(
      (doc) => {
        if (!disposed) setResult({ url, doc });
      },
      () => {
        if (!disposed) setResult({ url });
      },
    );
    return () => {
      disposed = true;
      void task.destroy();
    };
  }, [url]);

  if (result?.url !== url)
    return (
      <div
        className="absolute inset-0 flex items-center justify-center"
        role="status"
        aria-label="正在加载原文"
      >
        <LoaderCircle className="animate-spin" size={20} />
      </div>
    );
  if (!result.doc)
    return (
      <p role="alert" className="p-4 text-center">
        原文加载失败，请刷新重试。
      </p>
    );
  return children(result.doc);
}
