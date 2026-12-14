import {
  groupGraphRelations,
  type GraphConnection,
} from '@/components/artifact-force-graph/connections';
import {
  SelectWithSearch,
  SelectWithSearchFlagOptionType,
} from '@/components/originui/select-with-search';
import {
  findEntityDisplayNameByKeyword,
  getEntityDisplayName,
} from '@/components/structure-graph/adapters';
import { RepresentationRenderer } from '@/components/structure-graph/representation-renderer';
import { Card } from '@/components/ui/card';
import {
  useGenerateStatus,
  useTraceRunData,
} from '@/hooks/use-dataset-generate';
import {
  DatasetStructureKeys,
  useFetchDatasetStructureGraph,
  useKnowledgeBaseId,
} from '@/hooks/use-knowledge-request';
import { useQueryClient } from '@tanstack/react-query';
import { useCallback, useMemo, useState } from 'react';
import { useTranslation } from 'react-i18next';

import { StructureKind, ViewMode, ViewModeGenerateTypeMap } from './constants';
import { useRunEndEffect } from './hooks/use-run-end-effect';
import CompilationEmptyState from './empty-state';
import { CompilationLoadingCard } from './loading-card';
import { GraphConnectionDetails } from './graph-connection-details';

interface DatasetStructureViewProps {
  kind: StructureKind;
}

export function DatasetStructureView({ kind }: DatasetStructureViewProps) {
  const { t } = useTranslation();
  const queryClient = useQueryClient();
  const knowledgeBaseId = useKnowledgeBaseId();
  const [graphKeywords, setGraphKeywords] = useState('');
  const [selectedConnectionId, setSelectedConnectionId] = useState('');
  const { data, loading, isPlaceholderData } = useFetchDatasetStructureGraph(
    kind,
    graphKeywords,
  );
  const template = data?.templates?.[0];

  const generateType = ViewModeGenerateTypeMap[kind];
  const { data: structureRunData } = useTraceRunData(generateType);
  const { status: structureStatus } = useGenerateStatus(structureRunData);

  const handleRunEnd = useCallback(() => {
    queryClient.invalidateQueries({
      queryKey: DatasetStructureKeys.kind(knowledgeBaseId, kind),
    });
  }, [queryClient, knowledgeBaseId, kind]);

  useRunEndEffect(structureStatus, handleRunEnd);

  const entityOptions = useMemo<SelectWithSearchFlagOptionType[]>(
    () =>
      (template?.entities ?? []).map((entity) => {
        const name = getEntityDisplayName(entity);
        return {
          label: name,
          value: name,
          keywords: [name, ...(entity.aliases ?? [])],
        };
      }),
    [template?.entities],
  );

  // Only refill the select when the selected entity is still in the current
  // graph data, to avoid showing raw text with no matching option
  const selectedEntityName =
    kind === ViewMode.Graph && !isPlaceholderData && graphKeywords
      ? findEntityDisplayNameByKeyword(template?.entities ?? [], graphKeywords)
      : '';

  const entityNames = useMemo(
    () =>
      new Map(
        (template?.entities ?? []).map((entity) => [
          entity.id ?? entity.name ?? '',
          getEntityDisplayName(entity),
        ]),
      ),
    [template?.entities],
  );
  const focusedEntityId =
    (template?.entities ?? []).find(
      (entity) => getEntityDisplayName(entity) === selectedEntityName,
    )?.id ?? selectedEntityName;
  const neighborConnections = useMemo(() => {
    const neighbors = new Map<string, GraphConnection>();
    if (!focusedEntityId) return neighbors;
    for (const connection of groupGraphRelations(template?.relations ?? [])) {
      const { from, to } = connection;
      if (from !== focusedEntityId && to !== focusedEntityId) continue;
      const neighbor = from === focusedEntityId ? to : from;
      if (entityNames.has(neighbor)) neighbors.set(neighbor, connection);
    }
    return neighbors;
  }, [entityNames, focusedEntityId, template?.relations]);
  const neighborOptions = useMemo(
    () =>
      (template?.entities ?? [])
        .filter((entity) =>
          neighborConnections.has(entity.id ?? entity.name ?? ''),
        )
        .map((entity) => ({
          label: getEntityDisplayName(entity),
          value: entity.id ?? entity.name ?? '',
          keywords: [getEntityDisplayName(entity), ...(entity.aliases ?? [])],
        })),
    [neighborConnections, template?.entities],
  );
  const selectedNeighbor = neighborOptions.find(
    ({ value }) => neighborConnections.get(value)?.id === selectedConnectionId,
  )?.value;
  const selectedConnection = selectedNeighbor
    ? neighborConnections.get(selectedNeighbor)
    : undefined;

  const handleSelectEntity = useCallback((name: string) => {
    // Picking an option behaves like an Enter search: refetch the server-side
    // keyword subgraph for that entity and keep the node highlighted.
    setGraphKeywords(name);
    setSelectedConnectionId('');
  }, []);

  const handleCloseConnection = useCallback(() => {
    setSelectedConnectionId('');
  }, []);
  const handleConnectionClick = useCallback((connection: GraphConnection) => {
    setSelectedConnectionId(connection.id);
  }, []);
  const handleSelectNeighbor = useCallback(
    (id: string) => {
      setSelectedConnectionId(neighborConnections.get(id)?.id ?? '');
    },
    [neighborConnections],
  );

  const handleNoMatchEnter = useCallback(
    (keywords: string) => {
      // Enter on a keyword that exactly names an entity must behave like
      // picking it from the dropdown. Only unmatched text falls back to the
      // raw keyword subgraph with no highlighted node.
      const entityName = findEntityDisplayNameByKeyword(
        template?.entities ?? [],
        keywords,
      );
      if (entityName) {
        handleSelectEntity(entityName);
        return;
      }
      handleSelectEntity(keywords);
    },
    [template?.entities, handleSelectEntity],
  );

  if (loading && !data) {
    return <CompilationLoadingCard />;
  }

  if (!template && !graphKeywords) {
    return <CompilationEmptyState type={kind} data={structureRunData} />;
  }

  return (
    <Card className="flex-1 min-h-0 overflow-hidden flex border-border-button rounded-xl flex-col">
      <div className="flex flex-wrap justify-end gap-2 px-4 pt-4">
        {!!neighborOptions.length && (
          <SelectWithSearch
            options={neighborOptions}
            value={selectedNeighbor ?? ''}
            onChange={handleSelectNeighbor}
            placeholder={t('knowledgeCompilation.searchRelatedEntity')}
            allowClear
            alwaysShowSearch
            triggerClassName="w-64 max-w-full"
            testId="graph-related-entity"
          />
        )}
        {kind === ViewMode.Graph && (
          <SelectWithSearch
            options={entityOptions}
            value={selectedEntityName || graphKeywords}
            onChange={handleSelectEntity}
            placeholder={t('knowledgeCompilation.searchEntity')}
            allowClear
            alwaysShowSearch
            triggerClassName="w-96 max-w-full"
            onNoMatchEnter={handleNoMatchEnter}
            disableAutoSelectOnEnter
          />
        )}
      </div>
      <div className="relative flex min-h-0 flex-1 flex-col">
        <RepresentationRenderer
          template={template}
          highlightNodeId={selectedEntityName || null}
          onGraphEntitySelect={handleSelectEntity}
          onGraphConnectionClick={handleConnectionClick}
          selectedGraphConnectionId={selectedConnection?.id}
          onClearGraphConnection={
            selectedConnection ? handleCloseConnection : undefined
          }
          totalEntities={data?.total_entities}
          returnedEntities={data?.returned_entities}
        />
        {selectedConnection && (
          <GraphConnectionDetails
            key={selectedConnection.id}
            datasetId={knowledgeBaseId}
            connection={selectedConnection}
            entityNames={entityNames}
            onClose={handleCloseConnection}
          />
        )}
      </div>
    </Card>
  );
}
