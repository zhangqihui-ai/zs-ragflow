import { Button } from '@/components/ui/button';
import { SearchInput } from '@/components/ui/input';
import { Spin } from '@/components/ui/spin';
import { useWikiSummaryDocuments } from '@/hooks/use-wiki-summary-request';
import type { IWikiSummaryDocument } from '@/interfaces/database/dataset';
import { cn } from '@/lib/utils';
import { useDebounce } from 'ahooks';
import { FileText } from 'lucide-react';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';

type WikiSummaryListProps = {
  selectedDocumentId?: string;
  onSelect: (document: IWikiSummaryDocument) => void;
};

export function WikiSummaryList({
  selectedDocumentId,
  onSelect,
}: WikiSummaryListProps) {
  const { t } = useTranslation();
  const [search, setSearch] = useState('');
  const keywords = useDebounce(search.trim(), { wait: 350 });
  const {
    data,
    isPending,
    isError,
    refetch,
    hasNextPage,
    fetchNextPage,
    isFetchingNextPage,
  } = useWikiSummaryDocuments(keywords);
  const documents = data?.pages.flatMap(({ items }) => items) ?? [];

  const handleSearchChange = (event: React.ChangeEvent<HTMLInputElement>) =>
    setSearch(event.target.value);
  const loadMore = () => void fetchNextPage();
  const retry = () => void refetch();

  return (
    <div className="size-full flex flex-col gap-3">
      <SearchInput
        placeholder={t('knowledgeCompilation.wikiSummarySearch')}
        value={search}
        onChange={handleSearchChange}
      />
      <div className="flex-1 min-h-0 overflow-auto pb-3">
        <ul className="space-y-1">
          {documents.map((document) => (
            <WikiSummaryDocumentRow
              key={document.id}
              document={document}
              selected={selectedDocumentId === document.id}
              onSelect={onSelect}
            />
          ))}
        </ul>
        {(isPending || isFetchingNextPage) && (
          <div className="flex justify-center py-3">
            <Spin size="small" />
          </div>
        )}
        {isError && (
          <div className="flex justify-center">
            <Button variant="ghost" size="sm" onClick={retry}>
              {t('knowledgeCompilation.navLoadFailed')}
            </Button>
          </div>
        )}
        {!isPending && !isError && documents.length === 0 && (
          <p className="py-2 text-center text-sm text-text-secondary">
            {t('common.noDataFound')}
          </p>
        )}
        {hasNextPage && !isFetchingNextPage && !isError && (
          <div className="flex justify-center">
            <Button variant="ghost" size="sm" onClick={loadMore}>
              {t('knowledgeCompilation.claimsLoadMore', {
                remaining: (data?.pages[0]?.total ?? 0) - documents.length,
              })}
            </Button>
          </div>
        )}
      </div>
    </div>
  );
}

function WikiSummaryDocumentRow({
  document,
  selected,
  onSelect,
}: {
  document: IWikiSummaryDocument;
  selected: boolean;
  onSelect: (document: IWikiSummaryDocument) => void;
}) {
  const { t } = useTranslation();
  const handleClick = () => onSelect(document);
  return (
    <li>
      <Button
        variant="ghost"
        aria-pressed={selected}
        onClick={handleClick}
        className={cn(
          'w-full min-w-0 justify-start px-3 text-text-secondary',
          selected && 'bg-bg-card text-text-primary',
        )}
      >
        <FileText className="size-4 shrink-0" />
        <span
          className="min-w-0 flex-1 truncate text-left"
          title={document.name}
        >
          {document.name}
        </span>
        {!document.has_summary && (
          <span className="shrink-0 text-xs text-text-secondary">
            {t('knowledgeCompilation.wikiSummaryEmpty')}
          </span>
        )}
      </Button>
    </li>
  );
}
