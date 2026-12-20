import { SafeImg } from '@/components/safe-img';
import { Button } from '@/components/ui/button';
import { RehypeSanitizeAssistantMarkdown } from '@/constants/markdown-rehype-plugins';
import { MarkdownRemarkPlugins } from '@/constants/markdown-remark-plugins';
import type {
  IParsedMarkdownBlock,
  IParsedMarkdownDocument,
} from '@/interfaces/database/dataset';
import { cn } from '@/lib/utils';
import { FileText, RefreshCw } from 'lucide-react';
import {
  memo,
  useCallback,
  useEffect,
  useRef,
  type KeyboardEvent,
  type MouseEvent,
  type ReactNode,
} from 'react';
import { useTranslation } from 'react-i18next';
import ReactMarkdown from 'react-markdown';
import rehypeKatex from 'rehype-katex';
import rehypeRaw from 'rehype-raw';

const markdownRehypePlugins = [
  rehypeRaw,
  RehypeSanitizeAssistantMarkdown,
  rehypeKatex,
];

function MarkdownTable({ children }: { children?: ReactNode }) {
  return (
    <div className="my-2 overflow-x-auto">
      <table className="w-full border-collapse border border-border-button text-xs">
        {children}
      </table>
    </div>
  );
}

function MarkdownTh({ children }: { children?: ReactNode }) {
  return (
    <th className="border border-border-button bg-bg-card px-2.5 py-1.5 text-left font-medium text-text-primary">
      {children}
    </th>
  );
}

function MarkdownTd({ children }: { children?: ReactNode }) {
  return (
    <td className="border border-border-button px-2.5 py-1.5 align-top text-text-primary">
      {children}
    </td>
  );
}

function MarkdownPre({ children }: { children?: ReactNode }) {
  return (
    <pre className="my-2 overflow-x-auto rounded-md border border-border-button bg-bg-card p-3 font-mono text-xs leading-relaxed text-text-primary">
      {children}
    </pre>
  );
}

function MarkdownBlockquote({ children }: { children?: ReactNode }) {
  return (
    <blockquote className="my-2 border-l-2 border-border-button pl-3 text-text-secondary">
      {children}
    </blockquote>
  );
}

const markdownComponents = {
  img: SafeImg,
  table: MarkdownTable,
  th: MarkdownTh,
  td: MarkdownTd,
  pre: MarkdownPre,
  blockquote: MarkdownBlockquote,
};

const ParsedMarkdownBlockItem = memo(function ParsedMarkdownBlockItem({
  block,
  pdf,
  canLocateText,
  selected,
  highlighted,
  onSelect,
  onHover,
  registerRef,
}: {
  block: IParsedMarkdownBlock;
  pdf: boolean;
  canLocateText?: boolean;
  selected: boolean;
  highlighted: boolean;
  onSelect: (block: IParsedMarkdownBlock) => void;
  onHover: (index?: number) => void;
  registerRef: (index: number, el: HTMLDivElement | null) => void;
}) {
  const canLocate =
    (pdf && (Boolean(block.positions?.length) || !!block.page)) ||
    Boolean(canLocateText && block.markdown.trim());

  const setNodeRef = useCallback(
    (el: HTMLDivElement | null) => {
      registerRef(block.index, el);
    },
    [block.index, registerRef],
  );

  function handleClick(e: MouseEvent<HTMLDivElement>) {
    if (
      !canLocate ||
      (e.target as Element).closest('a,button') ||
      window.getSelection()?.toString()
    ) {
      return;
    }
    onSelect(block);
  }

  function handleKeyDown(e: KeyboardEvent<HTMLDivElement>) {
    if (canLocate && e.key === 'Enter' && e.target === e.currentTarget) {
      onSelect(block);
    }
  }

  function handleMouseEnter() {
    if (canLocate) onHover(block.index);
  }

  function handleMouseLeave() {
    if (canLocate) onHover(undefined);
  }

  return (
    <div
      ref={setNodeRef}
      role={canLocate ? 'button' : undefined}
      tabIndex={canLocate ? 0 : undefined}
      onClick={handleClick}
      onKeyDown={handleKeyDown}
      onMouseEnter={handleMouseEnter}
      onMouseLeave={handleMouseLeave}
      className={cn(
        'scroll-mt-4 rounded-md px-2.5 py-1.5 text-sm leading-6 text-text-primary transition-colors',
        '[&_h1]:text-lg [&_h1]:font-semibold [&_h1]:leading-7 [&_h1]:my-1',
        '[&_h2]:text-base [&_h2]:font-semibold [&_h2]:leading-6 [&_h2]:my-1',
        '[&_h3]:text-sm [&_h3]:font-semibold [&_h3]:leading-6 [&_h3]:my-1',
        '[&_p]:my-1 [&_ul]:my-1 [&_ul]:list-disc [&_ul]:pl-5 [&_ol]:my-1 [&_ol]:list-decimal [&_ol]:pl-5',
        canLocate && 'cursor-pointer hover:bg-bg-card',
        highlighted && !selected && 'bg-bg-card',
        selected &&
          'border-l-2 border-[var(--dashboard-blue)] bg-[color-mix(in_srgb,var(--dashboard-blue)_8%,transparent)]',
      )}
    >
      <ReactMarkdown
        remarkPlugins={MarkdownRemarkPlugins}
        rehypePlugins={markdownRehypePlugins}
        components={markdownComponents}
      >
        {block.markdown}
      </ReactMarkdown>
    </div>
  );
});

interface ParsedMarkdownViewProps {
  data?: IParsedMarkdownDocument;
  loading: boolean;
  error: boolean;
  sourceMode: boolean;
  pdf: boolean;
  canLocateText?: boolean;
  selectedBlockIndex?: number;
  hoveredBlockIndex?: number;
  scrollTarget?: { index: number; seq: number };
  onSelectBlock: (block: IParsedMarkdownBlock) => void;
  onHoverBlock: (index?: number) => void;
  onRetry: () => void;
}

export default function ParsedMarkdownView({
  data,
  loading,
  error,
  sourceMode,
  pdf,
  canLocateText,
  selectedBlockIndex,
  hoveredBlockIndex,
  scrollTarget,
  onSelectBlock,
  onHoverBlock,
  onRetry,
}: ParsedMarkdownViewProps) {
  const { t } = useTranslation();
  const blockRefs = useRef(new Map<number, HTMLDivElement>());

  const registerRef = useCallback(
    (index: number, el: HTMLDivElement | null) => {
      if (el) blockRefs.current.set(index, el);
      else blockRefs.current.delete(index);
    },
    [],
  );

  useEffect(() => {
    if (sourceMode || !scrollTarget) return;
    const node = blockRefs.current.get(scrollTarget.index);
    if (node) {
      node.scrollIntoView({ behavior: 'smooth', block: 'center' });
    }
  }, [scrollTarget, sourceMode]);

  if (loading && !data) {
    return (
      <div className="flex flex-1 flex-col gap-3 p-4">
        <div className="h-5 w-2/3 animate-pulse rounded bg-bg-card" />
        <div className="h-4 w-full animate-pulse rounded bg-bg-card" />
        <div className="h-4 w-5/6 animate-pulse rounded bg-bg-card" />
        <div className="h-24 w-full animate-pulse rounded bg-bg-card" />
      </div>
    );
  }

  if (error) {
    return (
      <div
        role="alert"
        className="flex flex-1 flex-col items-start gap-2.5 p-5 text-sm text-text-secondary"
      >
        <p>{t('chunk.markdownLoadError')}</p>
        <Button variant="outline" size="xs" onClick={onRetry}>
          <RefreshCw className="size-3.5" />
          {t('chunk.retry')}
        </Button>
      </div>
    );
  }

  if (!data?.available) {
    return (
      <div
        role="status"
        className="flex flex-1 flex-col items-center justify-center gap-2 p-8 text-center"
      >
        <FileText className="size-8 text-text-secondary opacity-50" />
        <p className="text-sm font-medium text-text-primary">
          {t('chunk.markdownUnavailable')}
        </p>
        <p className="max-w-sm text-xs leading-5 text-text-secondary">
          {t('chunk.markdownUnavailableHint')}
        </p>
      </div>
    );
  }

  if (sourceMode) {
    return (
      <div className="flex-1 min-h-0 overflow-y-auto px-3 py-3">
        <pre className="whitespace-pre-wrap break-words rounded-lg border border-border-button bg-bg-card p-3.5 font-mono text-xs leading-6 text-text-primary">
          {data.markdown || ''}
        </pre>
      </div>
    );
  }

  const blocks = data.blocks?.length
    ? data.blocks
    : data.markdown
      ? [{ index: 0, type: 'text', markdown: data.markdown }]
      : [];

  return (
    <div className="flex-1 min-h-0 overflow-y-auto px-3 py-3">
      <div className="rounded-lg border border-border-button bg-[var(--surface)] p-4">
        <div className="mb-3 flex flex-wrap items-center justify-between gap-2 rounded-md bg-bg-card px-2.5 py-1.5 text-xs text-text-secondary">
          <span>{t('chunk.markdownSourceHint')}</span>
          {pdf ? (
            <span>{t('chunk.markdownBlockLocateTip')}</span>
          ) : (
            canLocateText && <span>{t('chunk.markdownDocxLocateTip')}</span>
          )}
        </div>
        <div className="space-y-1.5">
          {blocks.map((block) => (
            <ParsedMarkdownBlockItem
              key={block.index}
              block={block}
              pdf={pdf}
              canLocateText={canLocateText}
              selected={selectedBlockIndex === block.index}
              highlighted={hoveredBlockIndex === block.index}
              onSelect={onSelectBlock}
              onHover={onHoverBlock}
              registerRef={registerRef}
            />
          ))}
        </div>
      </div>
    </div>
  );
}
