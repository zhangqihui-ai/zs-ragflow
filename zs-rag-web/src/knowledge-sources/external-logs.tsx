import { useMutation, useQueryClient } from "@tanstack/react-query";
import { ArrowLeft } from "lucide-react";
import { Link } from "react-router";
import { externalPath } from "../library-routes";
import { connector, sourceError, type SyncLog } from "./external-api";
import { FileKeys } from "./files-api";
import { SyncHistory, SyncLogKeys } from "./sync-history";

export function ExternalLogs({ entry }: { entry: SourceEntry }) {
  const client = useQueryClient();
  const retry = useMutation({
    mutationFn: (log: SyncLog) =>
      connector("/" + entry.id + "/resume-failed-sync", "POST", {
        kb_id: log.kb_id,
        task_id: log.id,
      }),
    onSuccess: async () => {
      await Promise.all([
        client.invalidateQueries({ queryKey: ["data-source"] }),
        client.invalidateQueries({ queryKey: SyncLogKeys.source(entry.id) }),
        client.invalidateQueries({ queryKey: FileKeys.all }),
      ]);
    },
  });
  return (
    <div className="library-page ks db-page">
      <header className="db-line">
        <Link to={externalPath}>
          <ArrowLeft size={16} />
          外部文档源
        </Link>
        <h2>{entry.name} · 同步日志</h2>
      </header>
      {retry.isError && <p role="alert">{sourceError(retry.error)}</p>}
      <SyncHistory id={entry.id} busy={retry.isPending} retry={retry.mutate} />
    </div>
  );
}
