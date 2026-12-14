import { Button } from '@/components/ui/button';
import {
  Sheet,
  SheetContent,
  SheetHeader,
  SheetTitle,
} from '@/components/ui/sheet';
import { Spin } from '@/components/ui/spin';
import {
  useWikiDocumentSummary,
  useWikiSummarySource,
} from '@/hooks/use-wiki-summary-request';
import type {
  IWikiSummaryDocument,
  IWikiSummaryPoint,
} from '@/interfaces/database/dataset';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';

export function WikiSummaryDetail({
  document,
}: {
  document: IWikiSummaryDocument;
}) {
  const { t } = useTranslation();
  const {
    data: summary,
    isPending,
    isError,
    refetch,
  } = useWikiDocumentSummary(document.id);
  const [sourceId, setSourceId] = useState<string>();
  const closeSource = () => setSourceId(undefined);
  const retry = () => void refetch();

  const sourceNumbers = new Map<string, number>();
  if (summary) {
    for (const point of [summary.overview, ...summary.points]) {
      for (const id of point.chunk_ids) {
        if (!sourceNumbers.has(id))
          sourceNumbers.set(id, sourceNumbers.size + 1);
      }
    }
  }

  return (
    <section className="flex h-full min-w-0 flex-col">
      <header className="border-b border-border-button px-5 py-4">
        <h2 className="truncate text-lg font-medium" title={document.name}>
          {document.name}
        </h2>
      </header>
      <div className="min-h-0 flex-1 overflow-y-auto px-5 py-4">
        {isPending ? (
          <Spin size="small" />
        ) : isError ? (
          <Button variant="ghost" size="sm" onClick={retry}>
            {t('knowledgeCompilation.navLoadFailed')}
          </Button>
        ) : summary ? (
          <div className="space-y-5">
            <section className="space-y-2">
              <h3 className="text-sm font-medium">
                {t('knowledgeCompilation.wikiSummaryOverview')}
              </h3>
              <SummaryPoint
                point={summary.overview}
                sourceNumbers={sourceNumbers}
                onSourceClick={setSourceId}
              />
            </section>
            <section className="space-y-2">
              <h3 className="text-sm font-medium">
                {t('knowledgeCompilation.wikiSummaryPoints')}
              </h3>
              <ul className="list-disc space-y-2 ps-5">
                {summary.points.map((point, index) => (
                  <li key={index}>
                    <SummaryPoint
                      point={point}
                      sourceNumbers={sourceNumbers}
                      onSourceClick={setSourceId}
                    />
                  </li>
                ))}
              </ul>
            </section>
          </div>
        ) : (
          <p className="text-sm text-text-secondary">
            {t('knowledgeCompilation.wikiSummaryEmpty')}
          </p>
        )}
      </div>
      {sourceId && (
        <WikiSummarySource
          key={sourceId}
          document={document}
          chunkId={sourceId}
          onClose={closeSource}
        />
      )}
    </section>
  );
}

function SummaryPoint({
  point,
  sourceNumbers,
  onSourceClick,
}: {
  point: IWikiSummaryPoint;
  sourceNumbers: Map<string, number>;
  onSourceClick: (id: string) => void;
}) {
  const { t } = useTranslation();
  const handleSourceClick = (event: React.MouseEvent<HTMLButtonElement>) =>
    onSourceClick(event.currentTarget.value);

  return (
    <p className="whitespace-pre-wrap break-words text-sm leading-relaxed text-text-secondary">
      {point.text}
      {point.chunk_ids.map((id) => (
        <Button
          key={id}
          value={id}
          variant="link"
          size="auto"
          onClick={handleSourceClick}
          className="ms-1 align-baseline text-xs"
          aria-label={t('knowledgeCompilation.wikiSummarySourceNumber', {
            number: sourceNumbers.get(id),
          })}
        >
          [{sourceNumbers.get(id)}]
        </Button>
      ))}
    </p>
  );
}

function WikiSummarySource({
  document,
  chunkId,
  onClose,
}: {
  document: IWikiSummaryDocument;
  chunkId: string;
  onClose: () => void;
}) {
  const { t } = useTranslation();
  const { data, isPending } = useWikiSummarySource(document.id, chunkId);
  return (
    <Sheet open onOpenChange={onClose}>
      <SheetContent
        aria-describedby={undefined}
        className="flex w-full max-w-full flex-col sm:w-1/2"
      >
        <SheetHeader className="min-w-0 pe-8">
          <SheetTitle className="break-words">{document.name}</SheetTitle>
          <p className="text-sm text-text-secondary">
            {t('knowledgeCompilation.wikiSummarySource')}
          </p>
        </SheetHeader>
        <div className="min-h-0 flex-1 overflow-y-auto">
          {isPending ? (
            <Spin size="small" />
          ) : (
            <p className="whitespace-pre-wrap break-words text-sm">
              {data || t('knowledgeCompilation.graphSourcesEmpty')}
            </p>
          )}
        </div>
      </SheetContent>
    </Sheet>
  );
}
