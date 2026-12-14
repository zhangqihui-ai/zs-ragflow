import { useFetchArtifactPage } from '@/hooks/use-knowledge-request';
import type { IWikiReference } from '@/interfaces/database/chat';
import type { IArtifact } from '@/interfaces/database/dataset';
import type { WikiPageType } from '@/utils/wiki-link-util';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import MarkdownEditor from './markdown-editor';
import { Button } from './ui/button';
import { Sheet, SheetContent, SheetHeader, SheetTitle } from './ui/sheet';

export default function WikiCitationPreview({
  page,
  onClose,
}: {
  page: IWikiReference;
  onClose: () => void;
}) {
  const { t } = useTranslation();
  const [linkedPages, setLinkedPages] = useState<IArtifact[]>([]);
  const linkedPage = linkedPages.at(-1);
  const currentPage = linkedPage ?? page;
  const { data, loading } = useFetchArtifactPage(currentPage, true, {
    datasetId: page.dataset_id,
    pageId: linkedPage ? undefined : page.page_id,
    documentId: page.document_id,
  });

  const openLinkedPage = (pageType: WikiPageType, slug: string) => {
    if (currentPage.page_type === pageType && currentPage.slug === slug) return;
    setLinkedPages((previous) => [
      ...previous,
      { page_type: pageType, slug, title: '' },
    ]);
  };

  const goBack = () => setLinkedPages((previous) => previous.slice(0, -1));

  return (
    <Sheet open onOpenChange={onClose}>
      <SheetContent
        aria-describedby={undefined}
        className="flex w-full max-w-full flex-col sm:w-1/2"
      >
        <SheetHeader className="shrink-0 pe-8">
          {linkedPage && (
            <Button variant="link" className="self-start p-0" onClick={goBack}>
              {t('common.back')}
            </Button>
          )}
          <SheetTitle className="break-words">
            {data?.title || currentPage.title || currentPage.slug}
          </SheetTitle>
        </SheetHeader>
        <div className="wiki-citation-preview min-h-0 flex-1 overflow-auto rounded-md border border-border-button">
          {data ? (
            <MarkdownEditor
              key={`${currentPage.page_type}/${currentPage.slug}`}
              content={data.content_md_rendered ?? ''}
              readOnly
              onWikiLinkClick={openLinkedPage}
            />
          ) : (
            <p role="status" className="p-4 text-sm text-text-secondary">
              {loading
                ? t('common.loading', { defaultValue: 'Loading…' })
                : t('chat.citationWikiUnavailable', {
                    defaultValue:
                      'This Wiki entry is unavailable or you no longer have access.',
                  })}
            </p>
          )}
        </div>
      </SheetContent>
    </Sheet>
  );
}
