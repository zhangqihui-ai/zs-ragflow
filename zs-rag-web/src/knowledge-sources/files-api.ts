import { api, readSession } from "../session";
import { listDatasets } from "../datasets-api";

export interface Entry {
  id: string;
  name: string;
  parent_id: string;
  source_type: string;
  type: string;
  size: number;
  create_time: number;
  connector_id?: string;
  connector_name?: string;
  connector_source?: string;
  kbs_info?: { kb_id: string; kb_name: string }[] | null;
}

export type PendingFile = { file: File; path: string };
export type FilePage = { files: Entry[]; parent_folder: Entry; total: number };
const Endpoint = "/api/v1/files";
export const FileKeys = {
  all: ["managed-files"] as const,
  page: (query: string) => [...FileKeys.all, "page", query] as const,
  path: (id: string) => [...FileKeys.all, "path", id] as const,
  folders: (id: string) => [...FileKeys.all, "folders", id] as const,
  datasets: (word: string, page: number) => ["source-datasets", word, page] as const,
};

export function protectedEntry(row: Entry) {
  return (
    row.source_type === "knowledgebase" ||
    (row.type === "folder" && ["skills", ".knowledgebase"].includes(row.name.toLowerCase()))
  );
}

export function listFiles(query: string, signal?: AbortSignal) {
  return api<FilePage>(Endpoint + "?" + query, { signal }, readSession());
}

export async function ancestors(id: string, signal: AbortSignal) {
  const result = await api<{ parent_folders: Entry[] }>(
    Endpoint + "/" + encodeURIComponent(id) + "/ancestors",
    { signal },
    readSession(),
  );
  return result.parent_folders.reverse();
}

async function children(id: string, signal: AbortSignal) {
  const rows: Entry[] = [];
  for (let page = 1; ; page++) {
    const params = new URLSearchParams({
      parent_id: id,
      page: String(page),
      page_size: "100",
      orderby: "name",
      desc: "false",
    });
    const data = await listFiles(params.toString(), signal);
    rows.push(...data.files);
    if (!data.files.length || rows.length >= data.total) return rows;
  }
}

export async function folders(id: string, signal: AbortSignal) {
  return (await children(id, signal)).filter(
    (row) => row.type === "folder" && !protectedEntry(row),
  );
}

export async function datasets(word: string, page: number, signal: AbortSignal) {
  const params = new URLSearchParams({ page: String(page), page_size: "20", keywords: word });
  const data = await listDatasets(params, readSession()!, signal);
  return {
    rows: data.data ?? [],
    total: data.total_datasets ?? data.total ?? data.data?.length ?? 0,
  };
}

function write<T>(suffix: string, body: object, signal: AbortSignal, method = "POST") {
  return api<T>(
    Endpoint + suffix,
    { method, body: body instanceof FormData ? body : JSON.stringify(body), signal },
    readSession(),
  );
}
export function createFolder(parent_id: string, name: string, signal: AbortSignal) {
  return write<Entry>("", { parent_id, name, type: "folder" }, signal);
}
export function moveFiles(
  src_file_ids: string[],
  dest_file_id: string,
  new_name: string,
  signal: AbortSignal,
) {
  return write("/move", { src_file_ids, dest_file_id, new_name }, signal);
}
export function removeFiles(ids: string[], signal: AbortSignal) {
  return write("", { ids }, signal, "DELETE");
}
export function linkFiles(
  file_ids: string[],
  kb_ids: string[],
  replace: boolean,
  signal: AbortSignal,
) {
  return write(
    "/link-to-datasets?mode=" + (replace ? "replace" : "add"),
    { file_ids, kb_ids },
    signal,
  );
}

// Go multipart strips directory prefixes. Create each directory once and submit its ID.
export async function uploadFiles(
  parent: string,
  queue: PendingFile[],
  signal: AbortSignal,
  completed: (item: PendingFile) => void,
) {
  const paths = new Map([["", parent]]);
  const listings = new Map<string, Entry[]>();
  for (const item of queue) {
    const parts = item.path.split("/");
    const name = parts.pop()!;
    let path = "";
    let id = parent;
    for (const part of parts) {
      if (!part || part === "." || part === ".." || /^(skills|\.knowledgebase)$/i.test(part))
        throw Error("目录名受保护或无效");
      path += "/" + part;
      if (!paths.has(path)) {
        if (!listings.has(id)) listings.set(id, await children(id, signal));
        const existing = listings
          .get(id)!
          .find((row) => row.name.toLowerCase() === part.toLowerCase());
        if (existing && (existing.type !== "folder" || protectedEntry(existing)))
          throw Error("无法写入同名条目 " + part);
        const folder = existing ?? (await createFolder(id, part, signal));
        if (!existing) listings.get(id)!.push(folder);
        paths.set(path, folder.id);
      }
      id = paths.get(path)!;
    }
    const form = new FormData();
    form.append("parent_id", id);
    form.append("file", item.file, name);
    await write("", form, signal);
    completed(item);
  }
}

export async function download(row: Entry) {
  const headers = new Headers({ Authorization: readSession()! });
  const workspace = sessionStorage.getItem("ragflow.activeWorkspace");
  if (workspace) headers.set("X-RAGFlow-Workspace", workspace);
  const response = await fetch(Endpoint + "/" + encodeURIComponent(row.id), { headers });
  if (
    !response.ok ||
    (!response.headers.has("Content-Disposition") &&
      response.headers.get("Content-Type")?.includes("application/json"))
  )
    throw Error("无法下载文件，请检查访问权限");
  const anchor = document.createElement("a");
  anchor.href = URL.createObjectURL(await response.blob());
  anchor.download = row.name;
  anchor.click();
  setTimeout(() => URL.revokeObjectURL(anchor.href), 30000);
}

export async function droppedFiles(transfer: DataTransfer) {
  const entries = Array.from(transfer.items, (item) => item.webkitGetAsEntry?.()).filter(
    (e): e is FileSystemEntry => !!e,
  );
  if (!entries.length) return Array.from(transfer.files, (file) => ({ file, path: file.name }));
  const files: PendingFile[] = [];
  async function walk(entry: FileSystemEntry) {
    if (entry.isFile) {
      const file = await new Promise<File>((ok, fail) =>
        (entry as FileSystemFileEntry).file(ok, fail),
      );
      files.push({ file, path: entry.fullPath.slice(1) });
    } else {
      const reader = (entry as FileSystemDirectoryEntry).createReader();
      for (;;) {
        const batch = await new Promise<FileSystemEntry[]>((ok, fail) =>
          reader.readEntries(ok, fail),
        );
        if (!batch.length) break;
        for (const child of batch) await walk(child);
      }
    }
  }
  for (const entry of entries) await walk(entry);
  return files;
}
