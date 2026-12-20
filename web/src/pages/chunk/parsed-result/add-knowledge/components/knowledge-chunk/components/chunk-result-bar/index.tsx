import { CreateButton } from '@/components/create-button';
import { Button } from '@/components/ui/button';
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
import { Checkbox } from '@/components/ui/checkbox';
import {
  chunkLayouts,
  type ChunkLayout,
  type ChunkDocType,
} from '@/interfaces/database/dataset';
import { cn } from '@/lib/utils';
import { ListFilter } from 'lucide-react';
import type { MouseEvent } from 'react';
import { useTranslation } from 'react-i18next';
import { ChunkTextMode } from '../../constant';

const TypeFilterOptions: Array<{
  value: 'all' | ChunkDocType;
  dotClass?: string;
}> = [
  { value: 'all' },
  { value: 'text', dotClass: 'bg-[var(--dashboard-blue)]' },
  { value: 'table', dotClass: 'bg-state-success' },
  { value: 'image', dotClass: 'bg-state-warning' },
];

interface ChunkResultBarProps {
  textMode: ChunkTextMode;
  changeChunkTextMode: (mode: ChunkTextMode) => void;
  available: number | undefined;
  handleSetAvailable: (value: number | undefined) => void;
  createChunk: () => void;
  handleInputChange?: React.ChangeEventHandler<HTMLInputElement>;
  searchString?: string;
  chunkType?: ChunkDocType;
  typeCounts?: Record<string, number>;
  layouts: ChunkLayout[];
  onLayouts: (layouts: ChunkLayout[]) => void;
  onFilterOpen: (open: boolean) => void;
  layoutCounts?: Partial<Record<ChunkLayout, number>>;
  layoutCountsError?: boolean;
  onType: (type?: ChunkDocType) => void;
  json: boolean;
}

export default function ChunkResultBar({
  textMode,
  changeChunkTextMode,
  available,
  handleSetAvailable,
  createChunk,
  handleInputChange,
  searchString,
  chunkType,
  typeCounts,
  layouts,
  onLayouts,
  onFilterOpen,
  layoutCounts,
  layoutCountsError,
  onType,
  json,
}: ChunkResultBarProps) {
  const readOnly = useDatasetEditButtonDisabled();
  const { t } = useTranslation();
  const nextMode =
    textMode === ChunkTextMode.Full
      ? ChunkTextMode.Ellipse
      : ChunkTextMode.Full;
  const activeType = chunkType ?? 'all';
  const types = TypeFilterOptions.filter(
    ({ value }) =>
      value === 'all' || value === activeType || typeCounts?.[value] !== 0,
  );
  const labels = chunkLayouts.filter(
    (label) => layouts.includes(label) || !!layoutCounts?.[label],
  );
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
  function toggle() {
    changeChunkTextMode(nextMode);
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
    <div className="flex flex-1 min-w-0 items-center justify-end gap-1.5">
      {!json && (
        <Button
          size="sm"
          variant="outline"
          className="px-2 text-xs shrink-0"
          onClick={toggle}
        >
          {t('chunk.' + nextMode)}
        </Button>
      )}
      <div
        role="group"
        aria-label={t('chunk.type')}
        className="hidden @[620px]:flex items-center gap-1 shrink-0"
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
      <div className="@[620px]:hidden shrink-0">
        <Select value={activeType} onValueChange={setType}>
          <SelectTrigger
            aria-label={t('chunk.type')}
            className="h-8 w-auto max-w-36 text-xs px-2 gap-1"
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
      <Popover onOpenChange={onFilterOpen}>
        <PopoverTrigger asChild>
          <Button
            size="icon"
            className="relative shrink-0"
            variant={
              available === undefined && !layouts.length
                ? 'outline'
                : 'secondary'
            }
            title={t('chunk.statusFilter')}
            aria-label={t('chunk.statusFilter')}
          >
            <ListFilter />
            {!!layouts.length && (
              <span className="absolute -top-1 -end-1 rounded-full bg-[var(--creation-primary)] text-[var(--surface)] text-[10px] size-4 leading-4">
                {layouts.length}
              </span>
            )}
          </Button>
        </PopoverTrigger>
        <PopoverContent align="end" className="w-52 max-h-[70vh] overflow-auto">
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
                  count={layoutCounts ? (layoutCounts[label] ?? 0) : undefined}
                  text={t('chunk.layouts.' + label)}
                  onToggle={toggleLayout}
                />
              ))}
            </div>
          )}
        </PopoverContent>
      </Popover>
      <SearchInput
        rootClassName="min-w-16 max-w-40 flex-1"
        className="text-xs"
        placeholder={t('common.search')}
        onChange={handleInputChange}
        value={searchString}
      />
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
    <label className="flex items-center gap-2 py-1.5 text-sm cursor-pointer">
      <Checkbox checked={checked} onCheckedChange={handleCheckedChange} />
      {text}
      {count != null && (
        <span className="ms-auto text-xs text-text-secondary">{count}</span>
      )}
    </label>
  );
}
