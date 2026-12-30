import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useState, type MouseEvent } from "react";
import { engines, selected, type Catalog } from "./database-model";
import { Dialog } from "./dialogs";
import { connector, sourceError, type SyncLog } from "./external-api";
import { FileKeys } from "./files-api";
import { SyncHistory, SyncLogKeys } from "./sync-history";

export function SyncLogDialog({ entry, close }: { entry: SourceEntry; close: () => void }) {
  const client = useQueryClient();
  const [choosing, setChoosing] = useState(false);
  const database = engines.includes(entry.source);
  const targets = entry.kb_ids ?? [];
  const path = "/" + entry.id;
  const schema = useQuery({
    queryKey: SyncLogKeys.catalog(entry.id),
    queryFn: ({ signal }) => connector<Catalog>(path + "/catalog", "GET", undefined, signal),
    enabled: database,
    retry: false,
    gcTime: 0,
  });
  const cat = schema.data;
  const running = entry.status === "1" || entry.status === "5";
  const blocked =
    database &&
    (running ||
      !targets.length ||
      !cat ||
      cat.read_only ||
      (!cat.query &&
        !cat.tables.some((t) => !t.missing && selected(cat.scope, cat.selected, t.name))));
  const action = useMutation({
    mutationFn: (task: SyncLog | string) =>
      typeof task === "string"
        ? connector(path + "/rebuild", "POST", { kb_id: task })
        : connector(path + "/resume-failed-sync", "POST", {
            kb_id: task.kb_id,
            task_id: task.id,
          }),
    onSuccess: async () => {
      setChoosing(false);
      await Promise.all([
        client.invalidateQueries({ queryKey: ["data-source"] }),
        client.invalidateQueries({ queryKey: SyncLogKeys.source(entry.id) }),
        client.invalidateQueries({ queryKey: SyncLogKeys.catalog(entry.id) }),
        client.invalidateQueries({ queryKey: FileKeys.all }),
      ]);
    },
  });
  function choose() {
    action.reset();
    setChoosing(true);
  }
  function cancel() {
    action.reset();
    setChoosing(false);
  }
  function rebuild(e: MouseEvent<HTMLButtonElement>) {
    const id = e.currentTarget.value;
    if (
      targets.includes(id) &&
      window.confirm(
        "全量重建将删除此连接在「" +
          (entry.kb_names?.[id] || id) +
          "」中的历史文档和同步日志，并从头同步。确认继续？",
      )
    )
      action.mutate(id);
  }
  const error = action.isError && <p role="alert">{sourceError(action.error)}</p>;
  return (
    <Dialog title={entry.name + " · 同步日志"} busy={action.isPending} close={close}>
      {!choosing && error}
      <SyncHistory id={entry.id} busy={action.isPending || blocked} retry={action.mutate}>
        {database && !cat?.read_only && targets.length > 0 && (
          <button disabled={action.isPending || blocked} onClick={choose}>
            全量重建
          </button>
        )}
      </SyncHistory>
      {choosing && (
        <Dialog title="选择要重建的知识库" close={cancel} busy={action.isPending}>
          <p>仅重建所选知识库，删除该连接在此库中的旧文档和日志后重新同步。</p>
          {targets.map((id) => (
            <button key={id} value={id} disabled={action.isPending || blocked} onClick={rebuild}>
              {entry.kb_names?.[id] || id}
            </button>
          ))}
          {error}
        </Dialog>
      )}
    </Dialog>
  );
}
