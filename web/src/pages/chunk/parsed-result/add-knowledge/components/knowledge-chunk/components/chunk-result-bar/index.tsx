import { CreateButton } from '@/components/create-button';
import { Button } from '@/components/ui/button';
import { Checkbox } from '@/components/ui/checkbox';
import { SearchInput } from '@/components/ui/input';
import {
  Popover,
  PopoverContent,
  PopoverTrigger,
} from '@/components/ui/popover';
import { Radio } from '@/components/ui/radio';
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select';
import { useDatasetEditButtonDisabled } from '@/ee/hooks/logic-hooks/use-permission';
import {
  chunkLayouts,
  type ChunkDocType,
  type ChunkLayout,
} from '@/interfaces/database/dataset';
import { cn } from '@/lib/utils';
import { Code2, Copy, Download, Eye, ListFilter } from 'lucide-react';
import type { MouseEvent } from 'react';
import { useTranslation } from 'react-i18next';
import { ChunkTextMode } from '../../constant';

export type ParseResultViewMode = 'chunks' | 'markdown' | 'json';

const FormatViewOptions: Array<{
  value: ParseResultViewMode;
  labelKey: string;
}> = [
  { value: 'chunks', labelKey: 'chunk.viewChunks' },
  { value: 'markdown', labelKey: 'chunk.viewMarkdown' },
  { value: 'json', labelKey: 'chunk.viewJson' },
];

const TypeFilterOptions: Array<{
  value: 'all' | ChunkDocType;
  dotClass?: string;
}> = [
  { value: 'all' },
  { value: 'text', dotClass: 'bg-[var(--dashboard-blue)]' },
  { value: 'table', dotClass: 'bg-state-success' },
  { value: 'image', dotClass: 'bg-state-warning' },
];

export interface ParseResultViewBarProps {
  viewMode: ParseResultViewMode;
  onViewModeChange: (mode: ParseResultViewMode) => void;
  available: number | undefined;
  handleSetAvailable: (value: number | undefined) => void;
  chunkType?: ChunkDocType;
  typeCounts?: Record<string, number>;
  layouts: ChunkLayout[];
  onLayouts: (layouts: ChunkLayout[]) => void;
  onFilterOpen: (open: boolean) => void;
  layoutCounts?: Partial<Record<ChunkLayout, number>>;
  layoutCountsError?: boolean;
  onType: (type?: ChunkDocType) => void;
  citedMode?: boolean;
  markdownAvailable?: boolean;
  markdownSourceMode?: boolean;
  onToggleMarkdownSource?: () => void;
  onCopyMarkdown?: () => void;
  onExportMarkdown?: () => void;
}

export function ParseResultViewBar({
  viewMode,
  onViewModeChange,
  available,
  handleSetAvailable,
  chunkType,
  typeCounts,
  layouts,
  onLayouts,
  onFilterOpen,
  layoutCounts,
  layoutCountsError,
  onType,
  citedMode,
  markdownAvailable,
  markdownSourceMode,
  onToggleMarkdownSource,
  onCopyMarkdown,
  onExportMarkdown,
}: ParseResultViewBarProps) {
  const { t } = useTranslation();
  const activeType = chunkType ?? 'all';
  const types = TypeFilterOptions.filter(
    ({ value }) =>
      value === 'all' || value === activeType || typeCounts?.[value] !== 0,
  );
  const labels = chunkLayouts.filter(
    (label) => layouts.includes(label) || !!layoutCounts?.[label],
  );
  const isMarkdown = viewMode === 'markdown';

  function handleFormatClick(e: MouseEvent<HTMLButtonElement>) {
    onViewModeChange(e.currentTarget.value as ParseResultViewMode);
  }
  function toggleLayout(label: ChunkLayout) {
    onLayouts(
      layouts.includes(label)
        ? layouts.filter((item) => item !== label)
        : [...layouts, label],
    );
  }
  function clearLayouts() {
    onLayouts([]);
  }
  function setStatus(value: string | number) {
    handleSetAvailable(Number(value) === -1 ? undefined : Number(value));
  }
  function setType(value: string) {
    onType(value === 'all' ? undefined : (value as ChunkDocType));
  }
  function handleTypePillClick(e: MouseEvent<HTMLButtonElement>) {
    setType(e.currentTarget.value);
  }
  function typeLabel(value: 'all' | ChunkDocType) {
    return value === 'all' ? t('chunk.all') : t('chunk.docType.' + value);
  }

  return (
    <div
      role="toolbar"
      aria-label={t('chunk.parseResult')}
      className="flex shrink-0 min-h-11 flex-wrap items-center justify-between gap-2 border-b border-border-button bg-[var(--surface)] px-2 @[500px]:px-3 py-1.5"
    >
      <div className="flex min-w-0 flex-wrap items-center gap-1.5">
        <div
          role="tablist"
          aria-label={t('chunk.parseResult')}
          className="inline-flex shrink-0 items-center gap-0.5 rounded-md bg-bg-card p-0.5"
        >
          {FormatViewOptions.map(({ value, labelKey }) => {
            const active = viewMode === value;
            return (
              <button
                key={value}
                type="button"
                role="tab"
                aria-selected={active}
                value={value}
                onClick={handleFormatClick}
                className={cn(
                  'h-7 rounded px-2.5 text-xs transition-colors whitespace-nowrap',
                  active
                    ? 'bg-[var(--creation-primary)] text-[var(--creation-on-primary)] font-medium shadow-xs'
                    : 'text-text-secondary hover:text-text-primary',
                )}
              >
                {t(labelKey)}
              </button>
            );
          })}
        </div>

        {!isMarkdown && !citedMode && (
          <>
            <span
              aria-hidden="true"
              className="mx-0.5 hidden h-4 w-px bg-border-button @[560px]:inline-block"
            />
            <div
              role="group"
              aria-label={t('chunk.type')}
              className="hidden @[560px]:flex items-center gap-1 shrink-0"
            >
              {types.map(({ value, dotClass }) => {
                const active = activeType === value;
                const count = typeCounts?.[value];
                return (
                  <Button
                    key={value}
                    type="button"
                    size="xs"
                    value={value}
                    variant={active ? 'secondary' : 'outline'}
                    aria-pressed={active}
                    onClick={handleTypePillClick}
                    className={cn(
                      'h-8 gap-1.5 px-2 text-xs font-normal',
                      active &&
                        'border-[var(--dashboard-blue)] text-[var(--dashboard-blue)] bg-[color-mix(in_srgb,var(--dashboard-blue)_8%,transparent)]',
                    )}
                  >
                    {dotClass && (
                      <span
                        className={cn('size-2 shrink-0 rounded-full', dotClass)}
                      />
                    )}
                    <span>{typeLabel(value)}</span>
                    {count != null && (
                      <span className="text-[11px] opacity-75">{count}</span>
                    )}
                  </Button>
                );
              })}
            </div>
            <div className="@[560px]:hidden shrink-0">
              <Select value={activeType} onValueChange={setType}>
                <SelectTrigger
                  aria-label={t('chunk.type')}
                  className="h-8 w-auto max-w-36 gap-1 px-2 text-xs"
                >
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  {types.map(({ value }) => {
                    const count = typeCounts?.[value];
                    const label =
                      value === 'all'
                        ? t('chunk.allTypes')
                        : t('chunk.docType.' + value);
                    return (
                      <SelectItem key={value} value={value}>
                        {count != null ? `${label} (${count})` : label}
                      </SelectItem>
                    );
                  })}
                </SelectContent>
              </Select>
            </div>
          </>
        )}
      </div>

      <div className="flex shrink-0 items-center gap-1.5">
        {isMarkdown ? (
          <>
            <Button
              type="button"
              size="xs"
              variant={markdownSourceMode ? 'secondary' : 'outline'}
              className="h-8 gap-1 px-2.5 text-xs"
              disabled={!markdownAvailable}
              onClick={onToggleMarkdownSource}
            >
              {markdownSourceMode ? (
                <Eye className="size-3.5" />
              ) : (
                <Code2 className="size-3.5" />
              )}
              <span>
                {markdownSourceMode
                  ? t('chunk.markdownViewRendered')
                  : t('chunk.markdownViewSource')}
              </span>
            </Button>
            <Button
              type="button"
              size="xs"
              variant="outline"
              className="h-8 gap-1 px-2.5 text-xs"
              disabled={!markdownAvailable}
              onClick={onCopyMarkdown}
            >
              <Copy className="size-3.5" />
              <span>{t('chunk.markdownCopy')}</span>
            </Button>
            <Button
              type="button"
              size="xs"
              variant="outline"
              className="h-8 gap-1 px-2.5 text-xs"
              disabled={!markdownAvailable}
              onClick={onExportMarkdown}
            >
              <Download className="size-3.5" />
              <span>{t('chunk.markdownExport')}</span>
            </Button>
          </>
        ) : (
          !citedMode && (
            <Popover onOpenChange={onFilterOpen}>
              <PopoverTrigger asChild>
                <Button
                  size="icon"
                  className="relative size-8 shrink-0"
                  variant={
                    available === undefined && !layouts.length
                      ? 'outline'
                      : 'secondary'
                  }
                  title={t('chunk.statusFilter')}
                  aria-label={t('chunk.statusFilter')}
                >
                  <ListFilter className="size-4" />
                  {!!layouts.length && (
                    <span className="absolute -top-1 -end-1 size-4 rounded-full bg-[var(--creation-primary)] text-[10px] leading-4 text-[var(--creation-on-primary)]">
                      {layouts.length}
                    </span>
                  )}
                </Button>
              </PopoverTrigger>
              <PopoverContent
                align="end"
                className="max-h-[70vh] w-52 overflow-auto"
              >
                <div className="mb-2 text-xs text-text-secondary">
                  {t('chunk.layoutStatus')}
                </div>
                <Radio.Group onChange={setStatus} value={available ?? -1}>
                  <div className="flex flex-col gap-2">
                    <Radio value={-1}>{t('chunk.all')}</Radio>
                    <Radio value={1}>{t('chunk.enabled')}</Radio>
                    <Radio value={0}>{t('chunk.disabled')}</Radio>
                  </div>
                </Radio.Group>
                {layoutCountsError && (
                  <p role="alert" className="mt-2 text-xs">
                    {t('chunk.layoutError')}
                  </p>
                )}
                {!layoutCounts && !layoutCountsError && (
                  <div role="status" className="mt-2 text-xs">
                    {t('chunk.layoutLoading')}
                  </div>
                )}
                {!!labels.length && (
                  <div className="mt-3 border-t border-[var(--border)] pt-2">
                    <div className="mb-1 flex items-center justify-between text-xs text-text-secondary">
                      {t('chunk.layoutFilter')}
                      {!!layouts.length && (
                        <Button
                          variant="static"
                          size="auto"
                          className="text-xs"
                          onClick={clearLayouts}
                        >
                          {t('chunk.layoutClear')}
                        </Button>
                      )}
                    </div>
                    {labels.map((label) => (
                      <LayoutFilterOption
                        key={label}
                        label={label}
                        checked={layouts.includes(label)}
                        count={
                          layoutCounts ? (layoutCounts[label] ?? 0) : undefined
                        }
                        text={t('chunk.layouts.' + label)}
                        onToggle={toggleLayout}
                      />
                    ))}
                  </div>
                )}
              </PopoverContent>
            </Popover>
          )
        )}
      </div>
    </div>
  );
}

interface ChunkManageBarProps {
  json: boolean;
  textMode: ChunkTextMode;
  changeChunkTextMode: (mode: ChunkTextMode) => void;
  createChunk: () => void;
  handleInputChange?: React.ChangeEventHandler<HTMLInputElement>;
  searchString?: string;
  onCopyPageJson?: () => void;
  canCopyJson?: boolean;
}

export default function ChunkResultBar({
  json,
  textMode,
  changeChunkTextMode,
  createChunk,
  handleInputChange,
  searchString,
  onCopyPageJson,
  canCopyJson,
}: ChunkManageBarProps) {
  const readOnly = useDatasetEditButtonDisabled();
  const { t } = useTranslation();
  const nextMode =
    textMode === ChunkTextMode.Full
      ? ChunkTextMode.Ellipse
      : ChunkTextMode.Full;

  function toggle() {
    changeChunkTextMode(nextMode);
  }

  return (
    <div className="flex flex-1 min-w-0 items-center justify-end gap-1.5">
      {!json && (
        <Button
          size="xs"
          variant="outline"
          className="h-8 shrink-0 px-2.5 text-xs"
          onClick={toggle}
        >
          {t('chunk.' + nextMode)}
        </Button>
      )}
      <SearchInput
        rootClassName="min-w-16 max-w-48 flex-1"
        className="h-8 text-xs"
        placeholder={t('common.search')}
        onChange={handleInputChange}
        value={searchString}
      />
      {json && (
        <Button
          type="button"
          size="xs"
          variant="outline"
          className="h-8 shrink-0 gap-1 px-2.5 text-xs"
          disabled={!canCopyJson}
          onClick={onCopyPageJson}
        >
          <Copy className="size-3.5" />
          <span>{t('chunk.jsonCopyPage')}</span>
        </Button>
      )}
      {!readOnly && !json && (
        <CreateButton
          className="size-8 min-w-0 p-0"
          title={t('chunk.createChunk')}
          aria-label={t('chunk.createChunk')}
          onClick={createChunk}
        />
      )}
    </div>
  );
}

function LayoutFilterOption({
  label,
  text,
  checked,
  count,
  onToggle,
}: {
  label: ChunkLayout;
  text: string;
  checked: boolean;
  count?: number;
  onToggle: (label: ChunkLayout) => void;
}) {
  function handleCheckedChange() {
    onToggle(label);
  }
  return (
    <label className="flex cursor-pointer items-center gap-2 py-1.5 text-sm">
      <Checkbox checked={checked} onCheckedChange={handleCheckedChange} />
      {text}
      {count != null && (
        <span className="ms-auto text-xs text-text-secondary">{count}</span>
      )}
    </label>
  );
}
