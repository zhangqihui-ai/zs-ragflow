import ArtifactForceGraph from '@/components/artifact-force-graph';
import { type GraphConnection } from '@/components/artifact-force-graph/connections';
import {
  SelectWithSearch,
  SelectWithSearchFlagOptionType,
} from '@/components/originui/select-with-search';
import { useKnowledgeGraphNodeColor } from '@/components/structure-graph/use-knowledge-graph-node-style';
import { Button } from '@/components/ui/button';
import { useFetchArtifactGraph } from '@/hooks/use-knowledge-request';
import {
  IArtifact,
  IArtifactGraph,
  IArtifactGraphEntity,
} from '@/interfaces/database/dataset';
import { X } from 'lucide-react';
import { useCallback, useMemo, useState } from 'react';
import { useTranslation } from 'react-i18next';

const GraphSearchTopN = 12;

const graphNodeId = (node: IArtifactGraphEntity) => node.graph_id ?? node.slug;

const mapNodeToValue = (node: IArtifactGraphEntity) => ({
  slug: node.slug,
  title: node.name,
  page_type: node.page_type ?? node.type,
});

type WikiGraphPanelProps = {
  selectedArtifact: IArtifact | null;
  onSelectArtifact: (artifact: IArtifact) => void;
  onClearArtifact: () => void;
};

export function WikiGraphPanel({
  selectedArtifact,
  onSelectArtifact,
  onClearArtifact,
}: WikiGraphPanelProps) {
  const { t } = useTranslation();
  const [keywords, setKeywords] = useState('');
  const [connectionSelection, setConnectionSelection] = useState<{
    data: IArtifactGraph;
    connection: GraphConnection;
  }>();
  const getTypeColor = useKnowledgeGraphNodeColor();
  const getPageColor = useCallback(
    (node: IArtifactGraphEntity) =>
      getTypeColor({ ...node, type: node.page_type ?? 'other' }),
    [getTypeColor],
  );
  const node = selectedArtifact
    ? `${selectedArtifact.page_type ?? 'entity'}/${selectedArtifact.slug}`
    : undefined;
  const { data } = useFetchArtifactGraph(node ? { node } : undefined);
  const { data: search, loading: searching } = useFetchArtifactGraph(
    { keywords, top_n: GraphSearchTopN },
    { enabled: Boolean(keywords) },
  );
  const isFocused = Boolean(node && data.root_id === node);
  const connection =
    connectionSelection?.data === data
      ? connectionSelection.connection
      : undefined;

  const options = useMemo(() => {
    const entities = new Map(
      data.entities.map((entity) => [graphNodeId(entity), entity]),
    );
    if (keywords && !searching) {
      for (const entity of search.entities)
        entities.set(graphNodeId(entity), entity);
    }
    return entities;
  }, [data.entities, keywords, search.entities, searching]);
  const entityOptions = useMemo<SelectWithSearchFlagOptionType[]>(
    () =>
      [...options.values()].map((entity) => ({
        label: entity.name,
        value: graphNodeId(entity),
        keywords: [entity.name, ...(entity.aliases ?? [])],
      })),
    [options],
  );
  const source = connection && options.get(connection.from);
  const target = connection && options.get(connection.to);
  const closeConnection = useCallback(
    () => setConnectionSelection(undefined),
    [],
  );
  const handleConnectionClick = useCallback(
    (connection: GraphConnection) => {
      setConnectionSelection({ data, connection });
    },
    [data],
  );

  const handleClickNode = useCallback(
    (artifact: IArtifact) => {
      setKeywords('');
      closeConnection();
      onSelectArtifact(artifact);
    },
    [closeConnection, onSelectArtifact],
  );

  const handleSelectEntity = useCallback(
    (slug: string) => {
      setKeywords('');
      closeConnection();
      if (!slug) {
        onClearArtifact();
        return;
      }
      const entity = options.get(slug);
      if (entity) {
        onSelectArtifact(mapNodeToValue(entity));
      }
    },
    [closeConnection, options, onSelectArtifact, onClearArtifact],
  );

  const handleNoMatchEnter = useCallback((keywords: string) => {
    setKeywords(keywords);
    return false;
  }, []);

  const renderMissingValue = useCallback(
    () => selectedArtifact?.title,
    [selectedArtifact],
  );
  const openSource = () => {
    if (source) handleClickNode(mapNodeToValue(source));
  };
  const openTarget = () => {
    if (target) handleClickNode(mapNodeToValue(target));
  };

  return (
    <div className="relative flex h-full flex-col gap-3">
      <SelectWithSearch
        options={entityOptions}
        value={node ?? ''}
        renderMissingValue={renderMissingValue}
        onChange={handleSelectEntity}
        placeholder={t('knowledgeCompilation.searchEntity')}
        allowClear
        alwaysShowSearch
        loading={Boolean(keywords) && searching}
        triggerClassName="w-96 max-w-full"
        onNoMatchEnter={handleNoMatchEnter}
      />
      <ArtifactForceGraph
        data={data}
        show
        getNodeId={graphNodeId}
        getNodeColor={getPageColor}
        showEntityLegend
        legendKind="wikiPage"
        mapNodeToValue={mapNodeToValue}
        onNodeClick={handleClickNode}
        highlightNodeId={isFocused ? node : undefined}
        showLinkDirections={isFocused}
        selectedConnectionId={connection?.id}
        onConnectionClick={handleConnectionClick}
        onClearConnection={closeConnection}
        countLabel={
          isFocused
            ? t('knowledgeCompilation.wikiGraphNeighborhoodCount', {
                pages: data.entities.length - 1,
                links: data.returned_relations ?? data.relations.length,
              })
            : undefined
        }
        totalEntities={data.total_entities}
        returnedEntities={data.returned_entities}
      />
      {connection && source && target && (
        <aside
          aria-label={t('knowledgeCompilation.wikiGraphLinkDetails')}
          className="absolute bottom-2 left-2 z-20 max-w-[calc(100%-1rem)] rounded-lg border border-border-button bg-bg-base px-2 py-1.5 shadow-sm"
        >
          <div className="flex items-center justify-between gap-2">
            <span className="text-xs text-text-secondary">
              {t(
                connection.bidirectional
                  ? 'knowledgeCompilation.wikiGraphMutualLink'
                  : 'knowledgeCompilation.wikiGraphOneWayLink',
              )}
            </span>
            <Button
              type="button"
              variant="ghost"
              size="icon"
              className="size-6"
              onClick={closeConnection}
              aria-label={t('common.close')}
            >
              <X className="size-3.5" />
            </Button>
          </div>
          <div className="flex min-w-0 items-center gap-1 text-sm">
            <Button
              type="button"
              variant="ghost"
              size="sm"
              className="h-7 min-w-0 px-1.5"
              title={source.name}
              onClick={openSource}
            >
              <span className="truncate">{source.name}</span>
            </Button>
            <span aria-hidden="true">
              {connection.bidirectional ? '↔' : '→'}
            </span>
            <Button
              type="button"
              variant="ghost"
              size="sm"
              className="h-7 min-w-0 px-1.5"
              title={target.name}
              onClick={openTarget}
            >
              <span className="truncate">{target.name}</span>
            </Button>
          </div>
        </aside>
      )}
    </div>
  );
}
