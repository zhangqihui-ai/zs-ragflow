import CopyToClipboard from '@/components/copy-to-clipboard';
import Image from '@/components/image';
import { Button } from '@/components/ui/button';
import { Card } from '@/components/ui/card';
import { Checkbox } from '@/components/ui/checkbox';
import { Switch } from '@/components/ui/switch';
import {
  Tooltip,
  TooltipContent,
  TooltipTrigger,
} from '@/components/ui/tooltip';
import { useDatasetEditButtonDisabled } from '@/ee/hooks/logic-hooks/use-permission';
import type { IChunk } from '@/interfaces/database/dataset';
import { cn } from '@/lib/utils';
import { sanitizeHtmlWithImagesAsText } from '@/utils/dom-util';
import type { CheckedState } from '@radix-ui/react-checkbox';
import { Pencil } from 'lucide-react';
import { memo, type MouseEvent, type KeyboardEvent } from 'react';
import { useTranslation } from 'react-i18next';
import { ChunkTextMode } from '../../constant';
import { sourceBoxes } from '../../locations';
import styles from './index.module.less';

interface Props {
  item: IChunk;
  index: number;
  checked: boolean;
  switchChunk: (available: number, ids: string[]) => void;
  editChunk: (id: string) => void;
  handleCheckboxClick?: (id: string, checked: boolean) => void;
  selected: boolean;
  clickChunkCard: (id: string, locate?: boolean) => void;
  textMode: ChunkTextMode;
  imageCacheKey?: number;
  focus: boolean;
  json: boolean;
  pdf: boolean;
  highlighted: boolean;
  onHover: (id: string) => void;
}
function ChunkCard({
  item,
  index,
  checked,
  switchChunk,
  editChunk,
  handleCheckboxClick,
  selected,
  clickChunkCard,
  textMode,
  imageCacheKey,
  focus,
  json,
  pdf,
  highlighted,
  onHover,
}: Props) {
  const { t } = useTranslation();
  const readOnly = useDatasetEditButtonDisabled() || json;
  const id = item.chunk_id;
  const type = String(item.doc_type_kwd ?? '').toLowerCase() || 'other';
  const labels =
    item.layout_types_kwd?.map((label) => t('chunk.layouts.' + label)) ?? [];
  const typeName = t('chunk.docType.' + type, {
    defaultValue: t('chunk.docType.other'),
  });
  const pages = pdf
    ? Array.from(new Set(sourceBoxes([item]).map((box) => box.page)))
    : [];
  const pageLabel =
    pages.length > 0 ? t('chunk.pageNumber', { page: pages.join(', ') }) : '';
  function change(value: boolean) {
    switchChunk(value ? 1 : 0, [id]);
  }
  function check(value: CheckedState) {
    handleCheckboxClick?.(id, value === true);
  }
  function edit() {
    if (!readOnly) editChunk(id);
  }
  function select() {
    clickChunkCard(id);
  }
  function locate() {
    clickChunkCard(id, true);
  }
  function handleClick(e: MouseEvent) {
    if (
      !(e.target as Element).closest('a,button') &&
      !window.getSelection()?.toString()
    )
      select();
  }
  function handleKey(e: KeyboardEvent) {
    if (e.key === 'Enter' && e.target === e.currentTarget) select();
  }
  function enter() {
    onHover(id);
  }
  function leave() {
    onHover('');
  }
  const thumbnail = item.image_id && (!focus || type === 'image') && !json;
  const jsonText = json
    ? JSON.stringify(
        {
          chunk_id: id,
          type,
          layout_types_kwd: item.layout_types_kwd,
          content: item.content_with_weight,
          positions: item.positions,
          available: item.available_int === 1,
        },
        null,
        2,
      )
    : '';
  return (
    <Card
      as="article"
      data-chunk={id}
      aria-current={selected || undefined}
      onMouseEnter={enter}
      onMouseLeave={leave}
      className={cn(
        'flex items-start gap-2.5 px-3 py-3 shadow-none',
        focus && 'rounded-none border-0 border-b',
        highlighted && 'border-[var(--dashboard-blue)] bg-bg-card',
        selected && styles.selected,
      )}
    >
      {!readOnly && handleCheckboxClick && (
        <Checkbox
          className="mt-1.5"
          checked={checked}
          onCheckedChange={check}
          aria-label={t('chunk.selectRow', { index })}
        />
      )}
      {thumbnail && (
        <Tooltip>
          <TooltipTrigger
            onClick={select}
            aria-label={t('chunk.selectRow', { index })}
            className="w-[16%] max-w-28 shrink-0"
          >
            <Image
              t={imageCacheKey}
              id={item.image_id}
              documentId={item.doc_id}
              className={cn(
                'w-full rounded object-contain',
                textMode === ChunkTextMode.Ellipse ? 'max-h-24' : 'max-h-36',
              )}
            />
          </TooltipTrigger>
          <TooltipContent className="p-0 max-w-[50vw]" side="left">
            <Image
              t={imageCacheKey}
              id={item.image_id}
              documentId={item.doc_id}
              className="max-h-[50vh] object-contain"
            />
          </TooltipContent>
        </Tooltip>
      )}
      <div className="flex-1 min-w-0">
        <div className="flex items-center gap-2 mb-1.5 text-xs text-text-secondary">
          <Button
            variant="static"
            size="auto"
            onClick={select}
            className={cn(
              'text-xs',
              selected && 'text-[var(--dashboard-blue)]',
            )}
          >
            #{String(index).padStart(2, '0')}　{typeName}
          </Button>
          {pageLabel && (
            <Button
              variant="static"
              size="auto"
              className="min-w-0 text-xs text-text-secondary hover:underline"
              onClick={locate}
              title={t('chunk.locate')}
            >
              <span className="truncate">{pageLabel}</span>
            </Button>
          )}
          <div className="ms-auto flex items-center gap-2">
            <CopyToClipboard
              text={json ? jsonText : item.content_with_weight}
              size="icon-xs"
              className="text-text-secondary hover:text-text-primary"
              aria-label={t('common.copy')}
            />
            {!readOnly && (
              <Button
                size="icon-xs"
                variant="ghost"
                aria-label={t('chunk.editChunk')}
                title={t('chunk.editChunk')}
                onClick={edit}
              >
                <Pencil className="size-3.5" />
              </Button>
            )}
            {!json && (
              <Switch
                checked={item.available_int === 1}
                aria-label={t('chunk.enabled')}
                onCheckedChange={change}
                disabled={readOnly}
              />
            )}
          </div>
        </div>
        {!json && !!labels.length && (
          <div className="flex gap-1 mb-1.5 flex-wrap text-xs text-text-secondary">
            {labels.slice(0, 2).map((label) => (
              <span
                key={label}
                className="rounded border border-[var(--border)] px-1.5"
              >
                {label}
              </span>
            ))}
            {labels.length > 2 && (
              <Tooltip>
                <TooltipTrigger className="px-1">
                  +{labels.length - 2}
                </TooltipTrigger>
                <TooltipContent>{labels.slice(2).join(' · ')}</TooltipContent>
              </Tooltip>
            )}
          </div>
        )}
        <div
          className={cn(styles.content, 'cursor-pointer text-sm leading-6')}
          tabIndex={0}
          onKeyDown={handleKey}
          onClick={handleClick}
          onDoubleClick={edit}
        >
          {json ? (
            <pre className="whitespace-pre-wrap break-all text-xs">
              {jsonText}
            </pre>
          ) : (
            <div
              className={cn(
                'whitespace-pre-wrap break-words',
                textMode === ChunkTextMode.Ellipse &&
                  'line-clamp-3 max-h-24 [&_tr:nth-child(n+3)]:hidden [&_thead~tbody_tr:nth-child(n+2)]:hidden',
              )}
              dangerouslySetInnerHTML={{
                __html: sanitizeHtmlWithImagesAsText(item.content_with_weight),
              }}
            />
          )}
        </div>
      </div>
    </Card>
  );
}
export default memo(ChunkCard);
