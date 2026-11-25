import { useFetchArtifactTopicList, useFetchDatasetStructureGraph } from '@/hooks/use-knowledge-request';
import { useFetchDatasetNav } from '@/hooks/use-dataset-nav-request';
import { useEffect, useState } from 'react';
import { useParams } from 'react-router';

const labels: Record<string, string> = {
  'llm-wiki': 'Wiki (维基)',
  tree: 'Tree/PageIndex (树 / 页面索引)',
  graph: 'Graph (知识图谱)',
  mindmap: 'Mindmap (思维导图)',
  timeline: 'Timeline (时间线)',
};

export function artifactTypeLabel(mode: string) {
  return labels[mode];
}

function useStructureExists(kind: string) {
  const { data, loading } = useFetchDatasetStructureGraph(kind);
  const exists = (data?.total_entities ?? 0) > 0 || (data?.total_relations ?? 0) > 0 || Boolean(data?.templates?.some(
    (template) => template.entities?.length || template.relations?.length,
  ));
  return { exists, loading };
}

export function useArtifactViews() {
  const { id } = useParams();
  const [selection, setSelection] = useState<{ id?: string; mode: string }>();
  const [resolvedId, setResolvedId] = useState<string>();
  const { topics, loading: wikiLoading } = useFetchArtifactTopicList();
  const { data: tree, loading: treeLoading } = useFetchDatasetNav();
  const graph = useStructureExists('graph');
  const mindmap = useStructureExists('mindmap');
  const timeline = useStructureExists('timeline');
  const available = [
    ['llm-wiki', topics.length > 0],
    ['tree', (tree?.total ?? 0) > 0],
    ['graph', graph.exists],
    ['mindmap', mindmap.exists],
    ['timeline', timeline.exists],
  ] as const;
  const availableModes = available.filter(([, exists]) => exists).map(([mode]) => mode);
  const loading = wikiLoading || treeLoading || graph.loading || mindmap.loading || timeline.loading;
  const selected = selection?.id === id ? selection?.mode : undefined;
  const automatic = graph.exists ? 'graph' : availableModes[0] ?? 'llm-wiki';
  const viewMode = selected ?? (id && resolvedId === id ? automatic : '');

  useEffect(() => {
    if (id && !loading) setResolvedId(id);
  }, [id, loading]);

  useEffect(() => {
    window.parent.postMessage({ type: 'zs-artifact-view', id, mode: viewMode || null }, location.origin);
    return () => window.parent.postMessage({ type: 'zs-artifact-view', id, mode: null }, location.origin);
  }, [id, viewMode]);

  function selectView(mode: string) {
    setSelection({ id, mode });
  }

  return { availableModes, viewMode, selectView };
}

export function ArtifactTypes({ modes, value, onChange }: {
  modes: readonly string[];
  value: string;
  onChange: (mode: string) => void;
}) {
  return (
    <ul className="artifact-types" aria-label="已生成的产物类型">
      {modes.map((mode) => (
        <li key={mode}>
          <button type="button" aria-pressed={value === mode} onClick={() => onChange(mode)}>
            {labels[mode]}
          </button>
        </li>
      ))}
    </ul>
  );
}
