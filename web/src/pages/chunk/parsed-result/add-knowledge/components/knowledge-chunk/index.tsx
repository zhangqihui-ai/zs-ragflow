import { useGetDocumentUrl } from '@/components/document-preview/hooks';
import { PageHeader } from '@/components/page-header';
import {
  AlertDialog,
  AlertDialogAction,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogHeader,
  AlertDialogTitle,
} from '@/components/ui/alert-dialog';
import { Button } from '@/components/ui/button';
import { Card } from '@/components/ui/card';
import {
  Popover,
  PopoverContent,
  PopoverTrigger,
} from '@/components/ui/popover';
import { RAGFlowPagination } from '@/components/ui/ragflow-pagination';
import { ResizableHandle, ResizablePanel } from '@/components/ui/resizable';
import message from '@/components/ui/message';
import {
  QueryStringMap,
  useNavigatePage,
} from '@/hooks/logic-hooks/navigate-hooks';
import {
  useFetchDocumentParsedMarkdown,
  useFetchNextChunkList,
  useSwitchChunk,
} from '@/hooks/use-chunk-request';
import type {
  ChunkDocType,
  ChunkLayout,
  IChunk,
  IParsedMarkdownBlock,
} from '@/interfaces/database/dataset';
import { cn } from '@/lib/utils';
import {
  ClaimsPanel,
  type ClaimsPanelState,
  type EvidencePanelState,
  NodeDetailPanel,
} from '@/pages/chunk/representation/components/claim-list';
import { getExtension } from '@/utils/document-util';
import { useVirtualizer } from '@tanstack/react-virtual';
import { useMemoizedFn, useSize } from 'ahooks';
import { ArrowLeft, CircleHelp } from 'lucide-react';
import {
  useCallback,
  useEffect,
  useLayoutEffect,
  useRef,
  useState,
} from 'react';
import {
  PanelGroup,
  type ImperativePanelGroupHandle,
} from 'react-resizable-panels';
import { useTranslation } from 'react-i18next';
import { useSearchParams } from 'react-router';
import ChunkCard from './components/chunk-card';
import CreatingModal from './components/chunk-creating-modal';
import ChunkResultBar, {
  ParseResultViewBar,
  type ParseResultViewMode,
} from './components/chunk-result-bar';
import CheckboxSets from './components/chunk-result-bar/checkbox-sets';
import DocumentHeader from './components/document-header';
import DocumentViewSwitch, {
  type ArtifactPanel,
} from './components/document-view-switch';
import ExtractionPanel from './components/extraction-panel';
import ParsedMarkdownView from './components/parsed-markdown-view';
import { ChunkTextMode } from './constant';
import {
  useChangeChunkTextMode,
  useDeleteChunkByIds,
  useUpdateChunk,
} from './hooks';
import {
  markdownBlockBoxId,
  parseMarkdownBlockBoxId,
  useSourceNavigation,
} from './use-source-navigation';

function markdownBlockLocateText(block?: IParsedMarkdownBlock) {
  if (!block?.markdown) return undefined;
  const raw = block.markdown.trim();
  if (!raw) return undefined;
  if (block.type === 'table') return raw;
  if (block.type === 'image') {
    const caption = raw
      .replace(/^>\s*\[图片\]\s*/u, '')
      .replace(/^>\s*/gmu, '')
      .trim();
    return caption || undefined;
  }
  return raw
    .replace(/^```[^\n]*\n?|\n?```$/g, '')
    .replace(/^\$\$\n?|\n?\$\$$/g, '')
    .replace(/^>\s?/gmu, '')
    .trim();
}

type Props = {
  artifactPanel?: ArtifactPanel;
  onFocusChange?: (focus: boolean) => void;
};
export default function Chunk({ artifactPanel, onFocusChange }: Props) {
  const { t } = useTranslation();
  const [params, setParams] = useSearchParams();
  const citedId = params.get('chunk_id') ?? '';
  const [filterIds, setFilterIds] = useState<string[]>([]);
  const [checked, setChecked] = useState<string[]>([]);
  const [chunkType, setChunkType] = useState<ChunkDocType>();
  const [layouts, setLayouts] = useState<ChunkLayout[]>([]);
  const [loadLayouts, setLoadLayouts] = useState(false);
  const [claims, setClaims] = useState<ClaimsPanelState | null>(null);
  const [evidence, setEvidence] = useState<EvidencePanelState | null>(null);
  const detail = !!(claims || evidence);
  const [focused, setFocused] = useState(false);
  const [extracting, setExtracting] = useState(false);
  const [tools, setTools] = useState<HTMLDivElement | null>(null);
  const [source, setSource] = useState<IParsedMarkdownBlock>();
  const [extractionSources, setExtractionSources] = useState<
    IParsedMarkdownBlock[]
  >([]);
  const [pdfSelectedField, setPdfSelectedField] = useState<{
    index: number;
    seq: number;
  }>();
  const pdfFieldSeqRef = useRef(0);
  const [viewMode, setViewMode] = useState<ParseResultViewMode>('chunks');
  const [markdownSourceMode, setMarkdownSourceMode] = useState(false);
  const [selectedMarkdownBlock, setSelectedMarkdownBlock] = useState<number>();
  const [markdownScrollTarget, setMarkdownScrollTarget] = useState<{
    index: number;
    seq: number;
  }>();
  const markdownScrollSeqRef = useRef(0);
  const json = viewMode === 'json';
  const markdownMode = viewMode === 'markdown';
  const group = useRef<ImperativePanelGroupHandle>(null);
  const previousLayout = useRef<number[]>([]);
  const root = useRef<HTMLDivElement>(null);
  const width = useSize(root)?.width;
  const stacked = !!width && width < (detail ? 870 : 610);
  const fileUrl = useGetDocumentUrl(false);
  const { navigateToDataFile, getQueryString } = useNavigatePage();
  const { removeChunk } = useDeleteChunkByIds();
  const { switchChunk } = useSwitchChunk();
  const { changeChunkTextMode, textMode } = useChangeChunkTextMode();
  const {
    chunkUpdatingLoading,
    onChunkUpdatingOk,
    showChunkUpdatingModal,
    hideChunkUpdatingModal,
    chunkId,
    chunkUpdatingVisible,
    documentId,
  } = useUpdateChunk();
  const query = useFetchNextChunkList(true, {
    chunkIds: filterIds,
    focusChunkId: citedId,
    layouts,
    loadLayouts,
    chunkType,
    locations: true,
  });
  const {
    data: { documentInfo: file, data: rows = [], total = 0, typeCounts },
    pagination,
    loading,
    searchString,
    available,
    handleSetAvailable,
    dataUpdatedAt,
  } = query;
  const parsedMarkdownQuery = useFetchDocumentParsedMarkdown(
    documentId,
    markdownMode,
  );
  const parsedMarkdown = parsedMarkdownQuery.data;
  const fileType =
    file?.type === 'pdf'
      ? 'pdf'
      : getExtension(file?.name ?? '') || file?.type || '';
  const pdf = fileType === 'pdf';
  const canLocateNonPdf = [
    'docx',
    'xls',
    'xlsx',
    'csv',
    'txt',
    'json',
  ].includes(fileType);
  const activeMarkdownBlock = extracting
    ? source
    : parsedMarkdown?.blocks?.find(
        (block) => block.index === selectedMarkdownBlock,
      );
  function clearType() {
    setChunkType(undefined);
    setLayouts([]);
  }
  const handleSelectMarkdownBlockFromPdf = useMemoizedFn((index: number) => {
    if (extracting) {
      pdfFieldSeqRef.current += 1;
      setPdfSelectedField({ index, seq: pdfFieldSeqRef.current });
      return;
    }
    setSelectedMarkdownBlock(index);
    markdownScrollSeqRef.current += 1;
    setMarkdownScrollTarget({ index, seq: markdownScrollSeqRef.current });
  });
  const nav = useSourceNavigation(
    query,
    pdf,
    citedId,
    !!checked.length,
    clearType,
    {
      active: markdownMode || extracting,
      blocks: extracting ? extractionSources : parsedMarkdown?.blocks,
      onSelectBlock: handleSelectMarkdownBlockFromPdf,
    },
  );
  const locate = nav.locateMarkdownBlock;
  useEffect(() => {
    if (extracting && source) locate(source);
  }, [extracting, source, locate]);
  const selected = rows.find((r) => r.chunk_id === nav.selected);
  const items = citedId ? rows.filter((r) => r.chunk_id === citedId) : rows;
  const listKey = nav.rowKey;
  const { current, size } = nav;
  const stableOffsetRef = useRef(nav.offset);
  if (!query.isPlaceholderData) {
    stableOffsetRef.current = nav.offset;
  }
  const displayOffset = query.isPlaceholderData
    ? stableOffsetRef.current
    : nav.offset;
  useEffect(() => {
    if (citedId || loading || query.listError || query.isPlaceholderData)
      return;
    const lastPage = Math.max(1, Math.ceil(total / size));
    if (current > lastPage) pagination.onChange?.(lastPage, size);
  }, [
    citedId,
    loading,
    query.listError,
    query.isPlaceholderData,
    total,
    current,
    size,
    pagination,
  ]);
  useLayoutEffect(() => {
    setChecked([]);
  }, [listKey, current, size, available, searchString, chunkType, layouts]);
  useEffect(() => {
    setSource(undefined);
    setExtractionSources([]);
    setPdfSelectedField(undefined);
    setExtracting(false);
    setSelectedMarkdownBlock(undefined);
    setMarkdownScrollTarget(undefined);
    setMarkdownSourceMode(false);
  }, [documentId]);
  useEffect(() => () => onFocusChange?.(false), [onFocusChange]);
  const handleIds = useMemoizedFn((ids: string[]) => {
    setFilterIds(ids);
    setChecked([]);
    pagination.onChange?.(1, size);
  });
  const selectAll = useCallback(
    (value: boolean) => setChecked(value ? rows.map((r) => r.chunk_id) : []),
    [rows],
  );
  const check = useCallback(
    (id: string, value: boolean) =>
      setChecked((ids) => (value ? [...ids, id] : ids.filter((i) => i !== id))),
    [],
  );
  const remove = useMemoizedFn(async () => {
    if (checked.length && (await removeChunk(checked, documentId)) === 0)
      setChecked([]);
  });
  const toggle = useMemoizedFn(async (value?: number, ids = checked) => {
    if (ids.length)
      await switchChunk({
        chunk_ids: ids,
        available_int: value,
        doc_id: documentId,
      });
  });
  function toggleFocus() {
    const layout = group.current?.getLayout() ?? [];
    if (!focused) previousLayout.current = layout;
    if (detail) {
      group.current?.setLayout(
        !focused
          ? [36, 26, 38]
          : previousLayout.current.length === 3
            ? previousLayout.current
            : [34, 26, 40],
      );
    } else {
      group.current?.setLayout(
        !focused
          ? [50, 50]
          : previousLayout.current.length === 2
            ? previousLayout.current
            : [40, 60],
      );
    }
    onFocusChange?.(!focused);
    setFocused(!focused);
  }
  function showAll() {
    setFilterIds([]);
    setParams((prev) => {
      const next = new URLSearchParams(prev);
      next.delete('chunk_id');
      next.delete('page');
      return next;
    });
  }
  function create() {
    void showChunkUpdatingModal();
  }
  function changeLayouts(next: ChunkLayout[]) {
    setLayouts(next);
    pagination.onChange?.(1, size);
  }
  function changeType(next?: ChunkDocType) {
    setChunkType(next);
    if (next === 'table') {
      setLayouts([]);
    } else if (next === 'image') {
      setLayouts((prev) => prev.filter((item) => item === 'figure'));
    } else if (next === 'text') {
      setLayouts((prev) => prev.filter((item) => item !== 'figure'));
    }
    pagination.onChange?.(1, size);
  }
  function clearAllFilters() {
    query.clearFilters();
    clearType();
    pagination.onChange?.(1, size);
  }
  function handleViewModeChange(next: ParseResultViewMode) {
    setViewMode(next);
  }
  function handleToggleMarkdownSource() {
    setMarkdownSourceMode((prev) => !prev);
  }
  const handleCopyMarkdown = useMemoizedFn(async () => {
    const content = parsedMarkdown?.markdown;
    if (!content) return;
    try {
      await navigator.clipboard.writeText(content);
      message.success(t('chunk.markdownCopied'));
    } catch {
      message.error(t('common.copyFailed'));
    }
  });
  const handleExportMarkdown = useMemoizedFn(() => {
    const content = parsedMarkdown?.markdown;
    if (!content) return;
    const rawName = (file?.name || 'document').replace(/\.[^.]+$/, '');
    const blob = new Blob([content], { type: 'text/markdown;charset=utf-8' });
    const url = URL.createObjectURL(blob);
    const link = document.createElement('a');
    link.href = url;
    link.download = `${rawName}.md`;
    document.body.appendChild(link);
    link.click();
    link.remove();
    URL.revokeObjectURL(url);
  });
  const handleCopyPageJson = useMemoizedFn(async () => {
    if (!items.length) return;
    const payload = items.map((item) => ({
      chunk_id: item.chunk_id,
      type: String(item.doc_type_kwd ?? '').toLowerCase() || 'other',
      layout_types_kwd: item.layout_types_kwd,
      content: item.content_with_weight,
      positions: item.positions,
      available: item.available_int === 1,
    }));
    try {
      await navigator.clipboard.writeText(JSON.stringify(payload, null, 2));
      message.success(t('chunk.jsonCopied'));
    } catch {
      message.error(t('common.copyFailed'));
    }
  });
  const handleSelectMarkdownBlock = useMemoizedFn(
    (block: IParsedMarkdownBlock) => {
      setSelectedMarkdownBlock(block.index);
      nav.locateMarkdownBlock(block);
    },
  );
  const handleHoverMarkdownBlock = useMemoizedFn((index?: number) => {
    nav.pdfProps.onHover(index !== undefined ? markdownBlockBoxId(index) : '');
  });
  const hoveredMarkdownBlock = nav.linked
    ? parseMarkdownBlockBoxId(nav.hover)
    : undefined;
  const handleRetryMarkdown = useMemoizedFn(() => {
    void parsedMarkdownQuery.refetch();
  });
  const preventHash = useCallback((e: React.MouseEvent) => {
    if ((e.target as Element).closest('a[href="#"]')) e.preventDefault();
  }, []);
  const handleConfirmOpenChange = useCallback(
    (open: boolean) => {
      if (!open) nav.cancelPendingJump();
    },
    [nav],
  );
  const confirmMessageKey =
    nav.confirmJump?.kind === 'clearChecked'
      ? 'chunk.clearCheckedConfirm'
      : nav.confirmJump?.kind === 'clearFilters'
        ? 'chunk.clearFiltersConfirm'
        : 'chunk.changePageConfirm';
  const confirmActionKey =
    nav.confirmJump?.kind === 'changePage'
      ? 'chunk.confirmJumpAction'
      : 'chunk.clearAndLocate';
  return (
    <main className="flex flex-col h-dvh min-w-0">
      {!onFocusChange && (
        <PageHeader>
          <Button
            variant="outline"
            onClick={navigateToDataFile(
              getQueryString(QueryStringMap.id) as string,
            )}
          >
            <ArrowLeft />
            {t('common.back')}
          </Button>
        </PageHeader>
      )}
      <Card className="flex flex-1 flex-col min-h-0 overflow-hidden p-0 shadow-none">
        <DocumentHeader
          file={file}
          focused={focused}
          onToggle={toggleFocus}
          pages={nav.pages}
        />
        <div ref={root} className="flex-1 min-h-0 min-w-0">
          <PanelGroup
            direction={stacked ? 'vertical' : 'horizontal'}
            ref={group}
          >
            <ResizablePanel
              id="artifact-tree"
              order={1}
              defaultSize={40}
              minSize={
                stacked
                  ? 25
                  : Math.min(45, Math.max(20, 30000 / (width || 1200)))
              }
            >
              <DocumentViewSwitch
                artifactPanel={artifactPanel}
                fileType={fileType}
                url={fileUrl}
                positions={
                  markdownMode || extracting
                    ? activeMarkdownBlock?.positions
                    : selected?.positions
                }
                selectedText={
                  markdownMode || extracting
                    ? markdownBlockLocateText(activeMarkdownBlock)
                    : selected?.content_with_weight
                }
                pdf={nav.pdfProps}
                onToggleLink={nav.toggleLink}
                onChunkIdsChange={handleIds}
                onClaimsPanelChange={setClaims}
                onEvidencePanelChange={setEvidence}
              />
            </ResizablePanel>
            <ResizableHandle withHandle className="bg-border-button" />
            {detail && (
              <ResizablePanel
                id="artifact-detail"
                order={2}
                defaultSize={30}
                minSize={20}
              >
                <article className="h-full flex flex-col min-h-0">
                  {claims && (
                    <div className="flex-1 min-h-0">
                      <ClaimsPanel {...claims} />
                    </div>
                  )}
                  {evidence && (
                    <div className="flex-1 min-h-0">
                      <NodeDetailPanel {...evidence} />
                    </div>
                  )}
                </article>
              </ResizablePanel>
            )}
            {detail && (
              <ResizableHandle withHandle className="bg-border-button" />
            )}
            <ResizablePanel
              id="chunk-list"
              order={detail ? 3 : 2}
              defaultSize={60}
              minSize={
                stacked
                  ? 30
                  : Math.min(50, Math.max(30, 31500 / (width || 1200)))
              }
            >
              <article className="flex h-full min-h-0 flex-col @container">
                <div className="flex h-12 shrink-0 items-center justify-between gap-2 border-b border-border-button bg-[var(--surface)] px-3">
                  <div
                    role="tablist"
                    aria-label={t('chunk.parseResult')}
                    className="flex h-full items-center gap-5"
                  >
                    {[t('chunk.parseResult'), '智能抽取'].map((title, i) => (
                      <button
                        key={title}
                        type="button"
                        role="tab"
                        aria-selected={extracting === (i === 1)}
                        onClick={() => setExtracting(i === 1)}
                        className={cn(
                          'inline-flex h-full items-center border-b-2 px-0.5 text-sm font-semibold',
                          extracting === (i === 1)
                            ? 'border-text-primary text-text-primary'
                            : 'border-transparent text-text-secondary hover:text-text-primary',
                        )}
                      >
                        {title}
                      </button>
                    ))}
                  </div>
                  {extracting ? (
                    <div ref={setTools} className="flex items-center gap-2" />
                  ) : (
                    <div className="flex items-center gap-1.5">
                      {citedId ? (
                        <Button variant="outline" size="xs" onClick={showAll}>
                          {t('chunk.viewAllChunks')}
                        </Button>
                      ) : markdownMode ? (
                        parsedMarkdown?.available && (
                          <span className="text-xs whitespace-nowrap text-text-secondary">
                            {parsedMarkdown.page_count
                              ? t('chunk.markdownSummary', {
                                  pages: parsedMarkdown.page_count,
                                })
                              : t('chunk.markdownChars', {
                                  count: parsedMarkdown.char_count ?? 0,
                                })}
                          </span>
                        )
                      ) : (
                        total > 0 &&
                        rows.length > 0 && (
                          <span
                            className={cn(
                              'text-xs whitespace-nowrap text-text-secondary',
                              query.isPlaceholderData && 'opacity-50',
                            )}
                          >
                            {displayOffset + 1}–{displayOffset + rows.length} /{' '}
                            {total}
                          </span>
                        )
                      )}
                      <Popover>
                        <PopoverTrigger asChild>
                          <Button
                            size="icon-xs"
                            variant="ghost"
                            aria-label={t('chunk.help')}
                            title={t('chunk.help')}
                          >
                            <CircleHelp className="size-3.5 text-text-secondary" />
                          </Button>
                        </PopoverTrigger>
                        <PopoverContent
                          align="end"
                          className="w-72 space-y-1.5 text-xs leading-5 text-text-secondary"
                        >
                          <p className="font-medium text-text-primary">
                            {t('chunk.parseResult')}
                          </p>
                          <p>{t('chunk.chunkResultTip')}</p>
                          <p>{t('chunk.helpEditTip')}</p>
                          {pdf && <p>{t('chunk.helpLinkTip')}</p>}
                        </PopoverContent>
                      </Popover>
                    </div>
                  )}
                </div>
                <ExtractionPanel
                  key={documentId}
                  id={documentId}
                  docName={file?.name}
                  tools={tools}
                  visible={extracting}
                  selectedFieldIndex={pdfSelectedField}
                  onSource={setSource}
                  onSourcesChange={setExtractionSources}
                />
                {!extracting && (
                  <>
                    <ParseResultViewBar
                      viewMode={viewMode}
                      onViewModeChange={handleViewModeChange}
                      available={available}
                      handleSetAvailable={handleSetAvailable}
                      chunkType={chunkType}
                      typeCounts={typeCounts}
                      layouts={layouts}
                      onLayouts={changeLayouts}
                      onFilterOpen={setLoadLayouts}
                      layoutCounts={query.layoutCounts}
                      layoutCountsError={query.layoutCountsError}
                      onType={changeType}
                      citedMode={Boolean(citedId)}
                      markdownAvailable={Boolean(parsedMarkdown?.available)}
                      markdownSourceMode={markdownSourceMode}
                      onToggleMarkdownSource={handleToggleMarkdownSource}
                      onCopyMarkdown={handleCopyMarkdown}
                      onExportMarkdown={handleExportMarkdown}
                    />
                    {!citedId && !markdownMode && (
                      <div
                        role="toolbar"
                        className="flex shrink-0 min-h-10 items-center justify-between gap-2 border-b border-border-button bg-bg-base px-2 @[500px]:px-3 py-1"
                      >
                        {!json &&
                          rows.length > 0 &&
                          !query.isPlaceholderData && (
                            <CheckboxSets
                              switchChunk={toggle}
                              removeChunk={remove}
                              selectAllChunk={selectAll}
                              allChecked={checked.length === rows.length}
                              count={checked.length}
                            />
                          )}
                        {json && (
                          <span className="truncate text-xs text-text-secondary">
                            {t('chunk.jsonFilteredSummary', {
                              count: items.length,
                            })}
                          </span>
                        )}
                        {(json || checked.length === 0) && (
                          <ChunkResultBar
                            json={json}
                            textMode={textMode}
                            changeChunkTextMode={changeChunkTextMode}
                            createChunk={create}
                            handleInputChange={query.handleInputChange}
                            searchString={searchString}
                            onCopyPageJson={handleCopyPageJson}
                            canCopyJson={items.length > 0}
                          />
                        )}
                      </div>
                    )}
                    {(markdownMode
                      ? parsedMarkdownQuery.isFetching
                      : loading) && (
                      <div
                        role="progressbar"
                        className="h-px animate-pulse bg-accent-primary"
                      />
                    )}
                    {markdownMode ? (
                      <ParsedMarkdownView
                        data={parsedMarkdown}
                        loading={parsedMarkdownQuery.isLoading}
                        error={parsedMarkdownQuery.isError}
                        sourceMode={markdownSourceMode}
                        pdf={pdf}
                        canLocateText={canLocateNonPdf}
                        selectedBlockIndex={selectedMarkdownBlock}
                        hoveredBlockIndex={hoveredMarkdownBlock}
                        scrollTarget={markdownScrollTarget}
                        onSelectBlock={handleSelectMarkdownBlock}
                        onHoverBlock={handleHoverMarkdownBlock}
                        onRetry={handleRetryMarkdown}
                      />
                    ) : (
                      <>
                        {!items.length && !loading && (
                          <div
                            role="status"
                            className="flex flex-1 flex-col items-start gap-2 p-5 text-sm text-text-secondary"
                          >
                            <p>
                              {query.listError
                                ? t('chunk.loadError')
                                : citedId
                                  ? t('chunk.citedChunkUnavailable')
                                  : t('chunk.noResults')}
                            </p>
                            {!query.listError &&
                              !citedId &&
                              (Boolean(searchString) ||
                                available !== undefined ||
                                Boolean(chunkType) ||
                                layouts.length > 0) && (
                                <Button
                                  variant="outline"
                                  size="xs"
                                  onClick={clearAllFilters}
                                >
                                  {t('chunk.clearAllFilters')}
                                </Button>
                              )}
                          </div>
                        )}
                        {!!items.length && (
                          <div
                            className={cn(
                              'flex flex-1 min-h-0 flex-col transition-opacity',
                              query.isPlaceholderData &&
                                'opacity-50 pointer-events-none',
                            )}
                          >
                            <ChunkVirtualList
                              key={listKey}
                              items={items}
                              selectedChunkId={nav.selected}
                              selectedChunkIds={checked}
                              textMode={textMode}
                              editChunk={showChunkUpdatingModal}
                              handleCheckboxClick={citedId ? undefined : check}
                              switchChunk={toggle}
                              clickChunkCard={nav.selectRow}
                              imageCacheKey={dataUpdatedAt}
                              focus={focused}
                              json={json}
                              pdf={pdf}
                              offset={displayOffset}
                              hover={nav.linked ? nav.hover : ''}
                              onHover={nav.pdfProps.onHover}
                              scrollTarget={nav.scrollTarget}
                            />
                          </div>
                        )}
                      </>
                    )}
                    {!citedId && !markdownMode && (
                      <footer
                        className="mt-auto flex h-12 shrink-0 items-center overflow-x-auto border-t border-border-button px-2 text-xs whitespace-nowrap [&>div]:ms-auto [&>div]:shrink-0 @max-[420px]:[&>div>span:first-child]:hidden [&_nav]:mx-1 [&_nav]:w-auto [&_button]:text-xs"
                        onClickCapture={preventHash}
                      >
                        <RAGFlowPagination
                          pageSize={size}
                          current={current}
                          total={total}
                          onChange={pagination.onChange}
                        />
                      </footer>
                    )}
                    {markdownMode && parsedMarkdown?.available && (
                      <footer className="mt-auto flex h-10 shrink-0 items-center justify-between gap-2 border-t border-border-button bg-[var(--surface)] px-3 text-xs text-text-secondary">
                        <span>
                          {t('chunk.markdownChars', {
                            count: parsedMarkdown.char_count ?? 0,
                          })}
                        </span>
                        {pdf ? (
                          <span>{t('chunk.markdownBlockLocateTip')}</span>
                        ) : (
                          canLocateNonPdf && (
                            <span>{t('chunk.markdownDocxLocateTip')}</span>
                          )
                        )}
                      </footer>
                    )}
                  </>
                )}
              </article>
            </ResizablePanel>
          </PanelGroup>
        </div>
      </Card>
      <AlertDialog
        open={Boolean(nav.confirmJump)}
        onOpenChange={handleConfirmOpenChange}
      >
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>{t('chunk.confirmJumpTitle')}</AlertDialogTitle>
            <AlertDialogDescription>
              {t(confirmMessageKey)}
            </AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel onClick={nav.cancelPendingJump}>
              {t('common.cancel')}
            </AlertDialogCancel>
            <AlertDialogAction onClick={nav.confirmPendingJump}>
              {t(confirmActionKey)}
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
      {chunkUpdatingVisible && (
        <CreatingModal
          doc_id={documentId}
          chunkId={chunkId}
          hideModal={hideChunkUpdatingModal}
          visible={chunkUpdatingVisible}
          loading={chunkUpdatingLoading}
          onOk={onChunkUpdatingOk}
          parserId={file.parser_id}
        />
      )}
    </main>
  );
}
interface ChunkVirtualListProps {
  items: IChunk[];
  selectedChunkId?: string;
  focus: boolean;
  json: boolean;
  pdf: boolean;
  offset: number;
  hover: string;
  onHover: (id: string) => void;
  scrollTarget?: { id: string };
  selectedChunkIds: string[];
  textMode: ChunkTextMode;
  editChunk: (chunkId: string) => void;
  handleCheckboxClick?: (chunkId: string, checked: boolean) => void;
  switchChunk: (available?: number, chunkIds?: string[]) => void;
  clickChunkCard: (chunkId: string, locate?: boolean) => void;
  imageCacheKey?: number;
}

// Owned by a separate component so each result set can remount it (key from
// the parent): the virtualizer and its scroll element are born together, so
// a fresh search starts from estimates instead of the previous set's stale
// per-index measured heights that made cards overlap.
function ChunkVirtualList({
  items,
  selectedChunkId,
  focus,
  json,
  pdf,
  offset,
  hover,
  onHover,
  scrollTarget,
  selectedChunkIds,
  textMode,
  editChunk,
  handleCheckboxClick,
  switchChunk,
  clickChunkCard,
  imageCacheKey,
}: ChunkVirtualListProps) {
  const scrollContainerRef = useRef<HTMLDivElement>(null);
  const virtualizer = useVirtualizer({
    count: items.length,
    getScrollElement: () => scrollContainerRef.current,
    estimateSize: () => 180,
    overscan: 5,
    getItemKey: (index) => items[index]?.chunk_id ?? index,
  });

  const targetIndex = items.findIndex(
    (item) => item.chunk_id === scrollTarget?.id,
  );
  useLayoutEffect(() => {
    if (targetIndex >= 0)
      virtualizer.scrollToIndex(targetIndex, { align: 'auto' });
  }, [targetIndex, scrollTarget, virtualizer]);
  return (
    <div
      ref={scrollContainerRef}
      className="flex-1 overflow-y-auto min-h-0 px-2 @[500px]:px-3 py-2"
    >
      <div
        style={{
          height: `${virtualizer.getTotalSize()}px`,
          width: '100%',
          position: 'relative',
        }}
      >
        {virtualizer.getVirtualItems().map((virtualItem) => {
          const item = items[virtualItem.index];
          return (
            <div
              key={virtualItem.key}
              data-index={virtualItem.index}
              ref={virtualizer.measureElement}
              style={{
                position: 'absolute',
                top: 0,
                left: 0,
                width: '100%',
                transform: `translateY(${virtualItem.start}px)`,
              }}
              className={focus ? '' : 'pb-2'}
            >
              <ChunkCard
                item={item}
                editChunk={editChunk}
                checked={selectedChunkIds.some((x) => x === item.chunk_id)}
                handleCheckboxClick={handleCheckboxClick}
                switchChunk={switchChunk}
                clickChunkCard={clickChunkCard}
                selected={item.chunk_id === selectedChunkId}
                index={offset + virtualItem.index + 1}
                json={json}
                pdf={pdf}
                focus={focus}
                highlighted={hover === item.chunk_id}
                onHover={onHover}
                textMode={textMode}
                imageCacheKey={imageCacheKey}
              />
            </div>
          );
        })}
      </div>
    </div>
  );
}
