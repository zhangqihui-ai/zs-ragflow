import { Button } from '@/components/ui/button';
import { SearchInput } from '@/components/ui/input';
import { Spin } from '@/components/ui/spin';
import { useWikiIndex, WikiIndexPageSize } from '@/hooks/use-wiki-index';
import type {
  IArtifact,
  IWikiIndexEntry,
  IWikiIndexSection,
  IWikiSummaryDocument,
} from '@/interfaces/database/dataset';
import { cn } from '@/lib/utils';
import { useDebounce } from 'ahooks';
import { groupBy } from 'lodash';
import { useState, type ChangeEvent } from 'react';
import { useTranslation } from 'react-i18next';

type WikiIndexProps = {
  selectedArtifact: IArtifact | null;
  selectedDocumentId?: string;
  onSelectArtifact: (artifact: IArtifact) => void;
  onSelectDocument: (document: IWikiSummaryDocument) => void;
};

export function WikiIndex(props: WikiIndexProps) {
  const { t } = useTranslation();
  const [search, setSearch] = useState('');
  const keywords = useDebounce(search.trim(), { wait: 350 });
  const query = useWikiIndex(keywords);
  const handleSearchChange = (event: ChangeEvent<HTMLInputElement>) =>
    setSearch(event.target.value);
  const retry = () => void query.refetch();

  return (
    <div className="flex min-h-0 min-w-0 flex-1 flex-col gap-3">
      <SearchInput
        placeholder={t('knowledgeCompilation.wikiIndexSearch')}
        aria-label={t('knowledgeCompilation.wikiIndexSearch')}
        value={search}
        onChange={handleSearchChange}
      />
      <div className="min-h-0 flex-1 space-y-5 overflow-auto pb-3">
        {query.isPending && <Spin size="small" />}
        {query.isError && (
          <Button variant="ghost" size="sm" onClick={retry}>
            {t('knowledgeCompilation.navLoadFailed')}
          </Button>
        )}
        {query.data?.map((section) => (
          <WikiIndexSection
            key={JSON.stringify([section.kind, keywords])}
            section={section}
            keywords={keywords}
            {...props}
          />
        ))}
      </div>
    </div>
  );
}

function WikiIndexSection({
  section,
  keywords,
  ...rowProps
}: WikiIndexProps & { section: IWikiIndexSection; keywords: string }) {
  const { t } = useTranslation();
  const [page, setPage] = useState(1);
  const { kind } = section;
  const query = useWikiIndex(keywords, { kind, page, enabled: page > 1 });
  const current = page === 1 ? section : query.data?.[0];
  const total = current?.total ?? section.total;
  // Group only actual Wiki entries. A topic page already represents its own path.
  const grouped = kind === 'entity' || kind === 'concept';
  const groups = Object.entries(
    groupBy(current?.items ?? [], (entry) =>
      grouped ? (entry.topic ?? '') : '',
    ),
  );
  const previous = () => setPage((value) => value - 1);
  const next = () => setPage((value) => value + 1);
  const retry = () => void query.refetch();
  const heading = t(`knowledgeCompilation.wikiIndexSections.${kind}`);

  return (
    <section className="min-w-0 space-y-2" aria-label={heading}>
      <h3 className="break-words text-sm font-semibold">
        {heading} ({total.toLocaleString()})
      </h3>
      {page > 1 && query.isPending && <Spin size="small" />}
      {page > 1 && query.isError && (
        <Button variant="ghost" size="sm" onClick={retry}>
          {t('knowledgeCompilation.navLoadFailed')}
        </Button>
      )}
      {current?.items.length === 0 && (
        <p className="text-sm text-text-secondary">{t('common.noDataFound')}</p>
      )}
      {groups.map(([topic, entries]) => (
        <div key={topic} className="min-w-0">
          {topic && (
            <h4 className="break-words px-2 text-xs font-medium text-text-secondary">
              {topic}
            </h4>
          )}
          <ul className="space-y-1">
            {entries.map((entry) => (
              <WikiIndexRow
                key={entry.document_id ?? entry.slug}
                entry={entry}
                {...rowProps}
              />
            ))}
          </ul>
        </div>
      ))}
      {(page > 1 || total > WikiIndexPageSize) && (
        <div className="flex flex-wrap items-center gap-2">
          <Button
            variant="ghost"
            size="sm"
            onClick={previous}
            disabled={page === 1}
          >
            {t('knowledgeCompilation.wikiIndexPrevious')}
          </Button>
          <span className="text-xs text-text-secondary">
            {page} / {Math.max(page, Math.ceil(total / WikiIndexPageSize))}
          </span>
          <Button
            variant="ghost"
            size="sm"
            onClick={next}
            disabled={!current || page * WikiIndexPageSize >= total}
          >
            {t('knowledgeCompilation.wikiIndexNext')}
          </Button>
        </div>
      )}
    </section>
  );
}

function WikiIndexRow({
  entry,
  selectedArtifact,
  selectedDocumentId,
  onSelectArtifact,
  onSelectDocument,
}: WikiIndexProps & { entry: IWikiIndexEntry }) {
  const selected = entry.document_id
    ? entry.document_id === selectedDocumentId
    : selectedArtifact?.slug === entry.slug &&
      selectedArtifact?.page_type === entry.page_type;
  const handleClick = () => {
    if (entry.document_id) {
      onSelectDocument({
        id: entry.document_id,
        name: entry.title,
        has_summary: true,
      });
    } else {
      onSelectArtifact(entry);
    }
  };

  return (
    <li className="min-w-0">
      <Button
        variant="ghost"
        aria-pressed={selected}
        onClick={handleClick}
        className={cn(
          'h-auto w-full min-w-0 flex-col items-start gap-0.5 whitespace-normal px-2 py-1.5 text-left',
          selected && 'bg-bg-card text-text-primary',
        )}
      >
        <span
          className="w-full truncate font-medium underline underline-offset-2 [color:var(--artifact-entity-accent,var(--dashboard-blue))]"
          title={entry.title}
        >
          {entry.title}
        </span>
        {entry.summary && (
          <span
            className="line-clamp-2 w-full break-words text-xs font-normal text-text-secondary"
            title={entry.summary}
          >
            {entry.summary}
          </span>
        )}
      </Button>
    </li>
  );
}
