import { Button } from '@/components/ui/button';
import { cn } from '@/lib/utils';
import { type ReactNode } from 'react';
import { useTranslation } from 'react-i18next';

interface GraphEntityLegendProps {
  kind: 'entity' | 'wikiPage';
  types: ReadonlyMap<string, string>;
  activeTypes: ReadonlySet<string>;
  summary: string;
  visibleSummary?: string;
  controls?: ReactNode;
  onSelectType: (type: string) => void;
  entitySubtypes?: {
    types: ReadonlyMap<string, string>;
    activeTypes: ReadonlySet<string>;
    onSelect: (type: string) => void;
  };
}

export function GraphEntityLegend({
  kind,
  types,
  activeTypes,
  summary,
  visibleSummary,
  controls,
  onSelectType,
  entitySubtypes,
}: GraphEntityLegendProps) {
  const { t } = useTranslation();
  const wiki = kind === 'wikiPage';
  const label = (type: string) =>
    t(
      `knowledgeCompilation.${wiki ? 'wikiGraphPageTypes' : 'graphEntityTypes'}.${type}`,
      { defaultValue: type },
    );
  const entries = [...types].sort(([left], [right]) =>
    label(left).localeCompare(label(right)),
  );
  const subtypeLabel = (type: string) =>
    t(`knowledgeCompilation.graphEntityTypes.${type}`, { defaultValue: type });

  return (
    <div className="absolute right-2 top-2 z-10 w-max max-w-[min(18rem,calc(100%-1rem))] rounded-lg border border-border-button bg-bg-base px-2 py-1.5 shadow-sm">
      {controls}
      <div
        role="group"
        aria-label={t(
          wiki
            ? 'knowledgeCompilation.wikiGraphPageLegend'
            : 'knowledgeCompilation.graphEntityLegend',
        )}
        className={cn(
          'flex flex-col overflow-y-auto',
          entitySubtypes ? 'max-h-[min(14rem,40dvh)]' : 'max-h-32',
        )}
      >
        {entries.map(([type, color]) => (
          <div key={type}>
            <EntityTypeButton
              type={type}
              label={label(type)}
              color={color}
              pressed={activeTypes.has(type)}
              muted={activeTypes.size > 0 && !activeTypes.has(type)}
              onSelect={onSelectType}
            />
            {type === 'entity' && entitySubtypes && (
              <div
                role="group"
                aria-label={t('knowledgeCompilation.wikiGraphEntitySubtypes')}
                className="ml-2 border-l border-border-button pl-1.5"
              >
                {[...entitySubtypes.types]
                  .sort(([a], [b]) =>
                    subtypeLabel(a).localeCompare(subtypeLabel(b)),
                  )
                  .map(([subtype, color]) => (
                    <EntityTypeButton
                      key={subtype}
                      type={subtype}
                      label={subtypeLabel(subtype)}
                      color={color}
                      pressed={entitySubtypes.activeTypes.has(subtype)}
                      muted={
                        (activeTypes.size > 0 && !activeTypes.has(type)) ||
                        (entitySubtypes.activeTypes.size > 0 &&
                          !entitySubtypes.activeTypes.has(subtype))
                      }
                      onSelect={entitySubtypes.onSelect}
                    />
                  ))}
              </div>
            )}
          </div>
        ))}
      </div>
      <div
        className="mt-1 space-y-0.5 border-t border-border-button pt-1 text-xs text-text-secondary"
        aria-live="polite"
      >
        <p>{summary}</p>
        {visibleSummary && <p>{visibleSummary}</p>}
      </div>
    </div>
  );
}

function EntityTypeButton({
  type,
  label,
  color,
  pressed,
  muted,
  onSelect,
}: {
  type: string;
  label: string;
  color: string;
  pressed: boolean;
  muted: boolean;
  onSelect: (type: string) => void;
}) {
  const handleClick = () => onSelect(type);
  return (
    <Button
      type="button"
      variant="ghost"
      size="sm"
      aria-pressed={pressed}
      title={label}
      className={cn(
        'h-5 w-full min-w-0 shrink-0 justify-start gap-1.5 rounded px-1.5 text-xs font-normal aria-pressed:bg-bg-card aria-pressed:ring-1 aria-pressed:ring-inset aria-pressed:ring-border-button',
        muted &&
          'text-text-secondary opacity-55 hover:opacity-100 focus-visible:opacity-100',
      )}
      onClick={handleClick}
    >
      <span
        aria-hidden="true"
        className="size-2 shrink-0 rounded-full"
        style={{ backgroundColor: color }}
      />
      <span className="truncate">{label}</span>
    </Button>
  );
}
