import type { IWikiReference } from '@/interfaces/database/chat';
import { BookOpen } from 'lucide-react';
import { lazy, Suspense } from 'react';
import { useTranslation } from 'react-i18next';
import { Button } from './ui/button';

const WikiCitationPreview = lazy(() => import('./wiki-citation-preview'));

export function WikiCitationDrawer({
  page,
  onClose,
}: {
  page: IWikiReference | null;
  onClose: () => void;
}) {
  if (!page) return null;

  return (
    <Suspense>
      <WikiCitationPreview page={page} onClose={onClose} />
    </Suspense>
  );
}

export function WikiCitationLinks({
  pages,
  onOpen,
}: {
  pages: IWikiReference[];
  onOpen: (page: IWikiReference) => void;
}) {
  const { t } = useTranslation();

  return (
    <section className="space-y-1 border-t border-border-button pt-2">
      <h3 className="text-xs font-medium text-text-secondary">
        {t('chat.citationWiki', { defaultValue: 'Wiki entries' })}
      </h3>
      <ul className="space-y-1">
        {pages.map((page) => {
          const handleOpen = () => onOpen(page);
          return (
            <li key={page.dataset_id + '/' + page.page_id}>
              <Button
                type="button"
                variant="link"
                aria-haspopup="dialog"
                className="h-auto max-w-full justify-start gap-1 whitespace-normal p-0 text-start text-accent-primary"
                onClick={handleOpen}
              >
                <BookOpen className="size-3 shrink-0" aria-hidden="true" />
                <span className="min-w-0 break-words">
                  {page.title || page.slug}
                </span>
              </Button>
            </li>
          );
        })}
      </ul>
    </section>
  );
}
