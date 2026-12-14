import ArtifactForceGraph from '@/components/artifact-force-graph';
import { groupGraphRelations } from '@/components/artifact-force-graph/connections';
import { adaptKnowledgeGraphToForceGraph } from '@/components/structure-graph/adapters';
import {
  getKnowledgeGraphNodeLabel,
  useKnowledgeGraphNodeColor,
} from '@/components/structure-graph/use-knowledge-graph-node-style';
import type { IGraphReference } from '@/interfaces/database/chat';
import type { IArtifactGraphEntity } from '@/interfaces/database/dataset';
import type { IStructureGraphResponse } from '@/interfaces/database/document-structure';
import { GraphConnectionDetails } from '@/pages/dataset/compilation/graph-connection-details';
import {
  getArtifactsStructure,
  getCitationDocumentGraph,
} from '@/services/knowledge-service';
import { useQuery } from '@tanstack/react-query';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Sheet, SheetContent, SheetHeader, SheetTitle } from './ui/sheet';

const getNodeId = (node: IArtifactGraphEntity) => node.slug;
const normalizeName = (name: string) =>
  name.trim().replace(/\s+/g, ' ').toLowerCase();

async function loadCitationGraph(reference: IGraphReference) {
  const { dataset_id, template_id, document_id, from, to, focus, type } =
    reference;

  for (const keywords of new Set([focus || from, from])) {
    const { data } = document_id
      ? await getCitationDocumentGraph(
          dataset_id,
          document_id,
          keywords,
          template_id,
        )
      : await getArtifactsStructure(dataset_id, 'graph', keywords, template_id);
    const response: IStructureGraphResponse | undefined = data?.data;
    const template = response?.templates?.find(
      (candidate) => candidate.template_id === template_id,
    );
    if (!template) continue;

    const graph = adaptKnowledgeGraphToForceGraph(template);
    const names = new Map(graph.entities.map((node) => [node.slug, node.name]));
    const connections = groupGraphRelations(graph.relations);
    for (const connection of connections) {
      const index = connection.relations.findIndex(
        (edge) =>
          normalizeName(names.get(edge.from) ?? edge.from) ===
            normalizeName(from) &&
          normalizeName(names.get(edge.to) ?? edge.to) === normalizeName(to) &&
          normalizeName(edge.type ?? '') === normalizeName(type),
      );
      if (index < 0) continue;
      const edge = connection.relations[index];
      const focusId =
        [edge.from, edge.to].find(
          (id) => normalizeName(names.get(id) ?? id) === normalizeName(focus),
        ) ?? edge.from;
      return { graph, names, connections, connection, index, focusId };
    }
  }
  return null;
}

export default function GraphCitationPreview({
  relation,
  onClose,
}: {
  relation: IGraphReference;
  onClose: () => void;
}) {
  const { t } = useTranslation();
  const nodeColor = useKnowledgeGraphNodeColor();
  const { data, isPending } = useQuery({
    queryKey: ['graphCitation', relation],
    queryFn: () => loadCitationGraph(relation),
  });
  const [selectedId, setSelectedId] = useState<string>();
  const connection =
    selectedId === undefined
      ? data?.connection
      : data?.connections.find(({ id }) => id === selectedId);

  return (
    <Sheet open onOpenChange={onClose}>
      <SheetContent
        aria-describedby={undefined}
        className="flex w-full max-w-full flex-col sm:w-1/2"
      >
        <SheetHeader className="shrink-0 pe-8">
          <SheetTitle className="break-words">
            {t('chat.citationGraph', { defaultValue: 'Knowledge graph' })}
          </SheetTitle>
          <p className="break-words text-sm text-text-secondary">
            {relation.from} → {relation.to}
          </p>
        </SheetHeader>
        {data ? (
          <>
            <div className="relative min-h-0 flex-1 overflow-hidden rounded-md border border-border-button">
              <ArtifactForceGraph
                data={data.graph}
                show
                getNodeId={getNodeId}
                getNodeColor={nodeColor}
                getNodeLabel={getKnowledgeGraphNodeLabel}
                highlightNodeId={data.focusId}
                selectedConnectionId={connection?.id}
                onConnectionClick={({ id }) => setSelectedId(id)}
                onClearConnection={() => setSelectedId('')}
              />
            </div>
            {connection && (
              <GraphConnectionDetails
                key={connection.id}
                inline
                datasetId={relation.dataset_id}
                connection={connection}
                entityNames={data.names}
                initialRelationIndex={
                  connection.id === data.connection.id ? data.index : undefined
                }
              />
            )}
          </>
        ) : (
          <p role="status" className="p-4 text-sm text-text-secondary">
            {isPending
              ? t('common.loading', { defaultValue: 'Loading…' })
              : t('chat.citationGraphUnavailable', {
                  defaultValue:
                    'This graph relation is unavailable or you no longer have access.',
                })}
          </p>
        )}
      </SheetContent>
    </Sheet>
  );
}
