import MarkdownContent from '@/components/next-markdown-content';
import { SelectWithSearch } from '@/components/originui/select-with-search';
import { Button } from '@/components/ui/button';
import { useGetKnowledgeSearchParams } from '@/hooks/route-hook';
import { useFetchDocumentStructureGraphById } from '@/hooks/use-document-request';
import { useQuery } from '@tanstack/react-query';
import { useState, type ReactNode } from 'react';
import { api, readSession } from '../session';

type WikiPage = { page_type: string; slug: string; title: string; summary: string };
type WikiPageList = { items: WikiPage[]; total: number };
type WikiPageDetail = WikiPage & { content_md_rendered: string };
const WikiPageSize = 30;
const DocumentWikiKeys = {
  list: (datasetId: string, documentId: string, page: number) =>
    ['document-wiki-list', datasetId, documentId, page] as const,
  detail: (datasetId: string, documentId: string, pageType?: string, slug?: string) =>
    ['document-wiki-detail', datasetId, documentId, pageType, slug] as const,
};

function wikiEndpoint(datasetId: string) {
  return '/api/v1/datasets/' + encodeURIComponent(datasetId) + '/artifacts';
}

function useDocumentWikiPages(datasetId: string, documentId: string, page: number) {
  return useQuery({
    queryKey: DocumentWikiKeys.list(datasetId, documentId, page),
    enabled: Boolean(datasetId && documentId),
    queryFn: ({ signal }) => {
      const query = new URLSearchParams({ document_id: documentId, page: String(page), page_size: String(WikiPageSize) });
      return api<WikiPageList>(wikiEndpoint(datasetId) + '?' + query, { signal }, readSession());
    },
  });
}

function useDocumentArtifacts() {
  const { knowledgeId: datasetId, documentId } = useGetKnowledgeSearchParams();
  const wiki = useDocumentWikiPages(datasetId, documentId, 1);
  const structure = useFetchDocumentStructureGraphById(datasetId, documentId);
  return {
    datasetId,
    documentId,
    hasWiki: (wiki.data?.total ?? 0) > 0,
    hasStructure: Boolean(structure.data?.templates?.length && !structure.isPlaceholderData),
    pending: Boolean(datasetId && documentId) && (wiki.isPending || (structure.loading && !structure.data)),
    wikiError: wiki.isError,
  };
}

export function DocumentArtifactPanel({ onChangeKind, children }: {
  onChangeKind: () => void;
  children: ReactNode;
}) {
  const { datasetId, documentId, hasWiki, hasStructure, pending, wikiError } = useDocumentArtifacts();
  const [namedKind, setNamedKind] = useState<'wiki' | 'structure'>();
  const kind = namedKind ?? (hasWiki ? 'wiki' : 'structure');

  function selectKind(next: 'wiki' | 'structure') {
    setNamedKind(next);
    onChangeKind();
  }

  if (!hasWiki && pending) return null;
  if (!hasWiki && !hasStructure && wikiError) {
    return <p role="alert" className="p-5 text-sm text-text-secondary">Wiki 产物读取失败，请重试。</p>;
  }
  return (
    <section className="flex h-full min-h-0 flex-col">
      {hasWiki && hasStructure && (
        <div className="flex gap-2 px-5 pt-2.5" role="group" aria-label="文档产物类型">
          <Button type="button" variant="outline" aria-pressed={kind === 'wiki'} onClick={() => selectKind('wiki')}>
            Wiki (维基)
          </Button>
          <Button type="button" variant="outline" aria-pressed={kind === 'structure'} onClick={() => selectKind('structure')}>
            结构化产物
          </Button>
        </div>
      )}
      {kind === 'wiki' && hasWiki ? (
        <DocumentWiki datasetId={datasetId} documentId={documentId} />
      ) : <div className="min-h-0 flex-1">{children}</div>}
    </section>
  );
}

function DocumentWiki({ datasetId, documentId }: { datasetId: string; documentId: string }) {
  const [page, setPage] = useState(1);
  const [selected, setSelected] = useState('');
  const list = useDocumentWikiPages(datasetId, documentId, page);
  const items = list.data?.items ?? [];
  const options = items.map(({ page_type, slug, title }) => ({ value: page_type + '/' + slug, label: title || slug }));
  const activeIndex = Math.max(0, options.findIndex((option) => option.value === selected));
  const active = items[activeIndex];
  const detail = useQuery({
    queryKey: DocumentWikiKeys.detail(datasetId, documentId, active?.page_type, active?.slug),
    enabled: Boolean(active),
    queryFn: ({ signal }) => {
      const path = encodeURIComponent(active.page_type) + '/' + active.slug.split('/').map(encodeURIComponent).join('/');
      const query = new URLSearchParams({ document_id: documentId });
      return api<WikiPageDetail>(wikiEndpoint(datasetId) + '/' + path + '?' + query, { signal }, readSession());
    },
  });

  function changePage(next: number) {
    setSelected('');
    setPage(next);
  }

  return (
    <div className="flex min-h-0 flex-1 flex-col gap-3 p-5" data-testid="document-wiki-artifact">
      <div className="flex shrink-0 items-center gap-2">
        <span className="shrink-0 text-sm font-medium">Wiki (维基)</span>
        <div className="min-w-0 flex-1">
          <SelectWithSearch options={options} value={options[activeIndex]?.value ?? ''}
            onChange={setSelected} placeholder="选择 Wiki 条目" testId="document-wiki-pages" />
        </div>
      </div>
      {(list.isError || detail.isError) && (
        <p role="alert" className="text-sm text-text-secondary">Wiki 产物读取失败，请重试。</p>
      )}
      <div className="min-h-0 flex-1 overflow-auto break-words" aria-busy={list.isFetching || detail.isFetching}>
        {detail.data && (
          <>
            <h3 className="mb-3 text-base font-semibold">{detail.data.title || active?.title || active?.slug}</h3>
            {detail.data.content_md_rendered
              ? <MarkdownContent content={detail.data.content_md_rendered} loading={false} />
              : <p className="text-sm text-text-secondary">{detail.data.summary || '暂无正文'}</p>}
          </>
        )}
      </div>
      {(page > 1 || (list.data?.total ?? 0) > WikiPageSize) && (
        <div className="flex shrink-0 items-center justify-between gap-2">
          <Button type="button" variant="outline" disabled={page === 1} onClick={() => changePage(page - 1)}>上一页</Button>
          <span className="text-sm text-text-secondary">第 {page} 页</span>
          <Button type="button" variant="outline" disabled={page * WikiPageSize >= (list.data?.total ?? 0)}
            onClick={() => changePage(page + 1)}>下一页</Button>
        </div>
      )}
    </div>
  );
}
