import { type GraphConnection } from '@/components/artifact-force-graph/connections';
import {
  Accordion,
  AccordionContent,
  AccordionItem,
  AccordionTrigger,
} from '@/components/ui/accordion';
import { Button } from '@/components/ui/button';
import { cn } from '@/lib/utils';
import { X } from 'lucide-react';
import { useId } from 'react';
import { useTranslation } from 'react-i18next';
import { GraphRelationSources } from './graph-relation-sources';

interface GraphConnectionDetailsProps {
  datasetId: string;
  connection: GraphConnection;
  entityNames: Map<string, string>;
  onClose?: () => void;
  inline?: boolean;
  initialRelationIndex?: number;
}

export function GraphConnectionDetails({
  datasetId,
  connection,
  entityNames,
  onClose,
  inline,
  initialRelationIndex,
}: GraphConnectionDetailsProps) {
  const { t } = useTranslation();
  const titleId = useId();
  const name = (id: string) => entityNames.get(id) ?? id;

  return (
    <aside
      aria-labelledby={titleId}
      className={cn(
        'flex min-h-0 flex-col overflow-hidden rounded-lg border border-border-button bg-bg-card',
        inline
          ? 'max-h-[42%] shrink-0'
          : 'absolute inset-x-2 bottom-2 z-20 max-h-[48%] shadow-sm sm:inset-x-auto sm:right-2 sm:top-56 sm:max-h-none sm:w-[min(26rem,55%)]',
      )}
    >
      <header className="flex shrink-0 items-start justify-between gap-2 border-b border-border-button p-3">
        <div className="min-w-0">
          <h3 id={titleId} className="break-words text-sm font-semibold">
            {name(connection.from)} {connection.bidirectional ? '↔' : '→'}{' '}
            {name(connection.to)}
          </h3>
          <p className="mt-1 text-xs text-text-secondary">
            {t('knowledgeCompilation.graphConnectionCount', {
              count: connection.relations.length,
            })}
          </p>
        </div>
        {onClose && (
          <Button
            type="button"
            variant="ghost"
            size="icon"
            className="size-7 shrink-0"
            aria-label={t('common.close')}
            onClick={onClose}
          >
            <X className="size-4" />
          </Button>
        )}
      </header>
      <Accordion
        type="multiple"
        defaultValue={
          initialRelationIndex === undefined
            ? []
            : [String(initialRelationIndex)]
        }
        className="min-h-0 overflow-y-auto px-3"
      >
        {connection.relations.map((relation, index) => (
          <AccordionItem key={index} value={String(index)}>
            <AccordionTrigger className="min-w-0 gap-2 py-3">
              <span className="min-w-0 break-words">
                <span className="block">
                  {name(relation.from)} → {name(relation.to)}
                </span>
                <span className="block text-xs text-text-secondary">
                  {t(`knowledgeCompilation.graphRelations.${relation.type}`, {
                    defaultValue:
                      relation.type ||
                      t('knowledgeCompilation.graphRelations.unknown'),
                  })}
                  {' · '}
                  {t('knowledgeCompilation.graphRelationSources')}
                </span>
              </span>
            </AccordionTrigger>
            <AccordionContent>
              <GraphRelationSources datasetId={datasetId} relation={relation} />
            </AccordionContent>
          </AccordionItem>
        ))}
      </Accordion>
    </aside>
  );
}
