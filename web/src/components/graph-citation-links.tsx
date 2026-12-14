import type { IGraphReference } from '@/interfaces/database/chat';
import { Network } from 'lucide-react';
import { lazy, Suspense } from 'react';
import { useTranslation } from 'react-i18next';
import { Button } from './ui/button';

const GraphCitationPreview = lazy(() => import('./graph-citation-preview'));

export function GraphCitationDrawer({
  relation,
  onClose,
}: {
  relation: IGraphReference | null;
  onClose: () => void;
}) {
  if (!relation) return null;
  return (
    <Suspense>
      <GraphCitationPreview relation={relation} onClose={onClose} />
    </Suspense>
  );
}

export function GraphCitationLinks({
  relations,
  onOpen,
}: {
  relations: IGraphReference[];
  onOpen: (relation: IGraphReference) => void;
}) {
  const { t } = useTranslation();
  return (
    <section className="space-y-1 border-t border-border-button pt-2">
      <h3 className="text-xs font-medium text-text-secondary">
        {t('chat.citationGraph', { defaultValue: 'Knowledge graph' })}
      </h3>
      <ul className="space-y-1">
        {relations.map((relation) => (
          <li key={JSON.stringify(relation)}>
            <Button
              type="button"
              variant="link"
              aria-haspopup="dialog"
              className="h-auto max-w-full justify-start gap-1 whitespace-normal p-0 text-start text-accent-primary"
              onClick={() => onOpen(relation)}
            >
              <Network className="size-3 shrink-0" aria-hidden="true" />
              <span className="min-w-0 break-words">
                {relation.from} → {relation.to} ·{' '}
                {t(`knowledgeCompilation.graphRelations.${relation.type}`, {
                  defaultValue: relation.type,
                })}
              </span>
            </Button>
          </li>
        ))}
      </ul>
    </section>
  );
}
