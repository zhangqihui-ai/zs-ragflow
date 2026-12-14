import type {
  IWikiIndexSection,
  WikiIndexKind,
} from '@/interfaces/database/dataset';
import { listWikiIndex } from '@/services/knowledge-service';
import { useQuery } from '@tanstack/react-query';
import { useKnowledgeBaseId } from './use-knowledge-request';

export const WikiIndexPageSize = 10;
export const WikiIndexKey = (datasetId: string) => ['wiki-index', datasetId];

export function useWikiIndex(
  keywords: string,
  {
    kind,
    page = 1,
    enabled = true,
  }: {
    kind?: WikiIndexKind;
    page?: number;
    enabled?: boolean;
  } = {},
) {
  const datasetId = useKnowledgeBaseId();
  return useQuery({
    queryKey: [...WikiIndexKey(datasetId), keywords, kind, page],
    enabled: Boolean(datasetId) && enabled,
    queryFn: async () => {
      const { data } = await listWikiIndex(datasetId, {
        keywords,
        kind,
        page,
        page_size: WikiIndexPageSize,
      });
      if (data.code !== 0) throw new Error('Could not load Wiki index');
      return data.data.sections as IWikiIndexSection[];
    },
  });
}
