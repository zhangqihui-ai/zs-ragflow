import { useFetchGraphRelationSources } from '@/hooks/use-chunk-request';
import { type IArtifactGraphRelation } from '@/interfaces/database/dataset';
import { useTranslation } from 'react-i18next';

interface GraphRelationSourcesProps {
  datasetId: string;
  relation: IArtifactGraphRelation;
}

export function GraphRelationSources({
  datasetId,
  relation,
}: GraphRelationSourcesProps) {
  const { t } = useTranslation();
  const {
    data: sources,
    isFetching,
    isError,
  } = useFetchGraphRelationSources(datasetId, relation);
  return (
    <div className="space-y-3" aria-live="polite">
      {sources?.map((source) => (
        <article
          key={source.chunk_id}
          className="space-y-2 rounded-md border border-border-button bg-bg-card p-3"
        >
          <h3 className="break-words text-sm font-medium">{source.doc_name}</h3>
          <p className="whitespace-pre-wrap break-words text-sm text-text-secondary">
            {source.content_with_weight}
          </p>
        </article>
      ))}
      {!sources?.length && (
        <p className="text-sm text-text-secondary">
          {t(
            isFetching
              ? 'knowledgeCompilation.graphSourcesLoading'
              : isError
                ? 'knowledgeCompilation.graphSourcesError'
                : 'knowledgeCompilation.graphSourcesEmpty',
          )}
        </p>
      )}
    </div>
  );
}
