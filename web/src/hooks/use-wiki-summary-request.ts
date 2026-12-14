import type {
  IWikiDocumentSummary,
  IWikiSummaryDocument,
} from '@/interfaces/database/dataset';
import knowledgeService, {
  getWikiDocumentSummary,
  listWikiSummaryDocuments,
} from '@/services/knowledge-service';
import { useInfiniteQuery, useQuery } from '@tanstack/react-query';
import { useKnowledgeBaseId } from './use-knowledge-request';

const WikiSummaryKeys = {
  all: (datasetId: string) => ['wiki-summaries', datasetId] as const,
  documents: (datasetId: string, keywords: string) =>
    [...WikiSummaryKeys.all(datasetId), 'documents', keywords] as const,
  detail: (datasetId: string, documentId: string) =>
    [...WikiSummaryKeys.all(datasetId), 'detail', documentId] as const,
  source: (datasetId: string, documentId: string, chunkId: string) =>
    [...WikiSummaryKeys.all(datasetId), 'source', documentId, chunkId] as const,
};

const DocumentsPerPage = 30;

export function useWikiSummaryDocuments(keywords: string) {
  const datasetId = useKnowledgeBaseId();
  return useInfiniteQuery({
    queryKey: WikiSummaryKeys.documents(datasetId, keywords),
    enabled: Boolean(datasetId),
    initialPageParam: 1,
    queryFn: async ({ pageParam }) => {
      const { data } = await listWikiSummaryDocuments(datasetId, {
        page: pageParam,
        page_size: DocumentsPerPage,
        keywords,
      });
      if (data.code !== 0) throw new Error('Could not load Wiki documents');
      return data.data as { items: IWikiSummaryDocument[]; total: number };
    },
    getNextPageParam: (lastPage, pages) =>
      pages.length * DocumentsPerPage < lastPage.total
        ? pages.length + 1
        : undefined,
  });
}

export function useWikiDocumentSummary(documentId: string) {
  const datasetId = useKnowledgeBaseId();
  return useQuery({
    queryKey: WikiSummaryKeys.detail(datasetId, documentId),
    enabled: Boolean(datasetId && documentId),
    queryFn: async () => {
      const { data } = await getWikiDocumentSummary(datasetId, documentId);
      if (data.code !== 0) throw new Error('Could not load Wiki summary');
      return (data.data ?? null) as IWikiDocumentSummary | null;
    },
  });
}

export function useWikiSummarySource(documentId: string, chunkId: string) {
  const datasetId = useKnowledgeBaseId();
  return useQuery({
    queryKey: WikiSummaryKeys.source(datasetId, documentId, chunkId),
    enabled: Boolean(datasetId && documentId && chunkId),
    queryFn: async () => {
      const { data } = await knowledgeService.getChunk({
        kb_id: datasetId,
        doc_id: documentId,
        chunk_id: chunkId,
      });
      if (data?.code !== 0) throw new Error('Could not load summary source');
      return (data.data?.content_with_weight ??
        data.data?.content ??
        '') as string;
    },
  });
}

export { WikiSummaryKeys };
