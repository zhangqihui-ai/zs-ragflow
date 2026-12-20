import { PdfDocument } from '@/components/document-preview/pdf-preview';
import { Button } from '@/components/ui/button';
import { Input } from '@/components/ui/input';
import message from '@/components/ui/message';
import { Spin } from '@/components/ui/spin';
import { cn } from '@/lib/utils';
import { useDebounce, useSize } from 'ahooks';
import {
  ChevronLeft,
  ChevronRight,
  Minus,
  Plus,
  RotateCcw,
  RotateCw,
  Scan,
  X,
} from 'lucide-react';
import type { PDFDocumentProxy } from 'pdfjs-dist';
import {
  PDFPageView,
  DefaultTextLayerFactory,
  EventBus,
} from 'pdfjs-dist/legacy/web/pdf_viewer';
import {
  useEffect,
  useLayoutEffect,
  useMemo,
  useRef,
  useState,
  type MouseEvent,
  type KeyboardEvent,
} from 'react';
import { useTranslation } from 'react-i18next';
import {
  boxAt,
  normalizeRotation,
  projectBox,
  unprojectPoint,
  type RotationAngle,
  type SourceBox,
} from '../../locations';

export interface PdfControls {
  page: number;
  boxes: SourceBox[];
  previews: Record<string, string>;
  active?: SourceBox;
  hover: string;
  showBoxes: boolean;
  linked: boolean;
  onHover: (id: string) => void;
  onSelect: (box: SourceBox) => void;
  onTurn: (page: number) => void;
  onToggle: () => void;
  onLoad: (total: number) => void;
  pending: boolean;
  failed: boolean;
}

type CandidateMenu = {
  x: number;
  y: number;
  items: SourceBox[];
};

export function ChunkPdf({ url, ...controls }: PdfControls & { url: string }) {
  return (
    <PdfDocument url={url}>
      {(doc) => <PdfReader {...controls} doc={doc} />}
    </PdfDocument>
  );
}

function PdfReader({
  doc,
  page,
  active,
  boxes,
  previews,
  hover,
  showBoxes,
  linked,
  onSelect,
  onHover,
  onToggle,
  onTurn,
  onLoad,
  pending,
  failed,
}: PdfControls & { doc: PDFDocumentProxy }) {
  const { t } = useTranslation();
  const [zoom, setZoom] = useState(100);
  const [rotation, setRotation] = useState<RotationAngle>(0);
  const [draft, setDraft] = useState(String(page));
  const [candidateMenu, setCandidateMenu] = useState<CandidateMenu | null>(
    null,
  );
  const total = doc.numPages;
  const current = Math.min(total, Math.max(1, page));
  const [viewport, setViewport] = useState<{
    page: number;
    width: number;
    height: number;
    displayWidth: number;
  }>();
  const [error, setError] = useState(false);
  const scroll = useRef<HTMLDivElement>(null);
  const canvas = useRef<HTMLDivElement>(null);
  const size = useSize(scroll);
  const debouncedWidth = useDebounce(size?.width, { wait: 120 });
  const containerWidth = debouncedWidth ?? size?.width ?? 0;
  const width = Math.floor((Math.max(1, containerWidth - 32) * zoom) / 100);
  const displayWidth = viewport?.displayWidth ?? width;

  useEffect(() => onLoad(total), [onLoad, total]);
  useEffect(() => {
    setDraft(String(current));
    scroll.current?.scrollTo(0, 0);
  }, [current]);
  useEffect(() => {
    setCandidateMenu(null);
  }, [current, boxes, showBoxes, active, rotation]);
  useEffect(() => {
    if (!candidateMenu) return;
    function onKeyDown(e: globalThis.KeyboardEvent) {
      if (e.key === 'Escape') setCandidateMenu(null);
    }
    window.addEventListener('keydown', onKeyDown);
    return () => window.removeEventListener('keydown', onKeyDown);
  }, [candidateMenu]);
  useEffect(() => {
    canvas.current?.replaceChildren();
    setViewport(undefined);
    setRotation(0);
  }, [doc]);
  useEffect(() => {
    const container = canvas.current;
    if (!container || width <= 1) return;
    let disposed = false;
    let view: PDFPageView | undefined;
    const staging = document.createElement('div');
    staging.style.cssText =
      'position:absolute;inset:0;visibility:hidden;pointer-events:none;overflow:hidden;';
    container.appendChild(staging);
    setError(false);
    doc
      .getPage(current)
      .then(async (pdfPage) => {
        if (disposed) return;
        const base = pdfPage.getViewport({ scale: 1 });
        const totalRotation = normalizeRotation(pdfPage.rotate + rotation);
        const rotatedBase = pdfPage.getViewport({
          scale: 1,
          rotation: totalRotation,
        });
        const scale = width / rotatedBase.width;
        view = new PDFPageView({
          container: staging,
          id: current,
          eventBus: new EventBus(),
          defaultViewport: pdfPage.getViewport({
            scale,
            rotation: totalRotation,
          }),
          scale: (scale * 72) / 96,
          textLayerFactory: new DefaultTextLayerFactory(),
        });
        view.setPdfPage(pdfPage);
        await view.draw();
        if (disposed) return;
        staging.style.cssText = '';
        container.replaceChildren(staging);
        setViewport({
          page: current,
          width: base.width,
          height: base.height,
          displayWidth: width,
        });
      })
      .catch(() => {
        if (!disposed) {
          staging.remove();
          setError(true);
        }
      });
    return () => {
      disposed = true;
      view?.cancelRendering();
      if (staging.parentNode === container && container.childElementCount > 1) {
        staging.remove();
      }
    };
  }, [doc, current, width, rotation]);
  const pageBoxes = useMemo(
    () =>
      boxes.filter(
        (b) =>
          b.page === current &&
          (!viewport || (b.left < viewport.width && b.top < viewport.height)),
      ),
    [boxes, current, viewport],
  );
  const parts = useMemo(
    () =>
      active ? boxes.filter((b) => b.id === active.id && b.page <= total) : [],
    [boxes, active, total],
  );
  const target = useRef<HTMLSpanElement>(null);
  useLayoutEffect(() => {
    if (active?.page === viewport?.page)
      target.current?.scrollIntoView({ block: 'nearest', inline: 'nearest' });
  }, [active, viewport]);
  function applyPage() {
    const value = Number(draft);
    setDraft(String(current));
    if (!Number.isInteger(value) || value < 1 || value > total) {
      message.info(t('chunk.invalidPage', { total }));
    } else if (value !== current) onTurn(value);
  }
  function handleKey(e: KeyboardEvent<HTMLInputElement>) {
    if (e.key === 'Enter') applyPage();
    if (e.key === 'Escape') e.currentTarget.blur();
    if (e.key === 'ArrowUp' || e.key === 'ArrowDown') {
      e.preventDefault();
      const value = current + (e.key === 'ArrowUp' ? 1 : -1);
      if (value > 0 && value <= total) onTurn(value);
    }
  }
  function selectPage(e: React.FocusEvent<HTMLInputElement>) {
    e.currentTarget.select();
  }
  function previous() {
    onTurn(current - 1);
  }
  function next() {
    onTurn(current + 1);
  }
  function zoomIn() {
    setZoom((v) => Math.min(v + 25, 250));
  }
  function zoomOut() {
    setZoom((v) => Math.max(v - 25, 50));
  }
  function fit() {
    setZoom(100);
  }
  function rotateLeft() {
    setRotation((prev) => normalizeRotation(prev - 90));
  }
  function rotateRight() {
    setRotation((prev) => normalizeRotation(prev + 90));
  }
  function editPage(e: React.ChangeEvent<HTMLInputElement>) {
    setDraft(e.target.value);
  }
  function restorePage() {
    setDraft(String(current));
  }
  function hits(e: MouseEvent<HTMLDivElement>) {
    if (
      !showBoxes ||
      viewport?.page !== current ||
      !window.getSelection()?.isCollapsed
    )
      return [];
    const rect = e.currentTarget.getBoundingClientRect();
    const pt = unprojectPoint(
      (e.clientX - rect.left) / rect.width,
      (e.clientY - rect.top) / rect.height,
      viewport.width,
      viewport.height,
      rotation,
    );
    return boxAt(pageBoxes, pt.x, pt.y);
  }
  function handleClick(e: MouseEvent<HTMLDivElement>) {
    const found = hits(e).filter(
      (box, i, list) => list.findIndex((other) => other.id === box.id) === i,
    );
    if (found.length > 1) {
      const rect = e.currentTarget.getBoundingClientRect();
      const x = Math.min(
        78,
        Math.max(22, ((e.clientX - rect.left) / rect.width) * 100),
      );
      const y = Math.min(
        82,
        Math.max(8, ((e.clientY - rect.top) / rect.height) * 100),
      );
      setCandidateMenu({ x, y, items: found });
      return;
    }
    setCandidateMenu(null);
    if (found.length === 1) onSelect(found[0]);
  }
  function stopMenuPropagation(e: MouseEvent) {
    e.stopPropagation();
  }
  function closeCandidates() {
    setCandidateMenu(null);
  }
  function choose(e: MouseEvent<HTMLButtonElement>) {
    e.stopPropagation();
    const box = candidateMenu?.items[Number(e.currentTarget.value)];
    setCandidateMenu(null);
    if (box) onSelect(box);
  }
  function handleMove(e: MouseEvent<HTMLDivElement>) {
    if (linked && showBoxes) onHover(hits(e)[0]?.id ?? '');
  }
  function leave() {
    onHover('');
  }
  function step(e: MouseEvent<HTMLButtonElement>) {
    const index = parts.findIndex((b) => b.part === active?.part);
    onSelect(
      parts[
        (index + Number(e.currentTarget.value) + parts.length) % parts.length
      ],
    );
  }
  const prevLabel = t('chunk.prevPage'),
    nextLabel = t('chunk.nextPage');
  return (
    <>
      <div className="flex items-center gap-1 h-11 shrink-0 border-b border-border-button px-2 text-xs">
        <Button
          size="icon-sm"
          variant="ghost"
          disabled={current <= 1}
          onClick={previous}
          aria-label={prevLabel}
          title={prevLabel}
        >
          <ChevronLeft />
        </Button>
        <Input
          className="w-11 px-1 text-center h-7 text-xs"
          aria-label={t('chunk.pdfPage')}
          inputMode="numeric"
          value={draft}
          onFocus={selectPage}
          onChange={editPage}
          onBlur={restorePage}
          onKeyDown={handleKey}
        />
        <span className="whitespace-nowrap">/ {total}</span>
        <Button
          size="icon-sm"
          variant="ghost"
          disabled={current >= total}
          onClick={next}
          aria-label={nextLabel}
          title={nextLabel}
        >
          <ChevronRight />
        </Button>
        <Button
          size="icon-sm"
          className="ms-auto"
          variant="ghost"
          disabled={zoom <= 50}
          onClick={zoomOut}
          aria-label={t('chunk.zoomOut')}
        >
          <Minus />
        </Button>
        <Button
          size="xs"
          variant="ghost"
          className="px-1"
          onClick={fit}
          title={t('chunk.fit')}
        >
          {zoom === 100 ? t('chunk.fit') : zoom + '%'}
        </Button>
        <Button
          size="icon-sm"
          variant="ghost"
          disabled={zoom >= 250}
          onClick={zoomIn}
          aria-label={t('chunk.zoomIn')}
        >
          <Plus />
        </Button>
        <Button
          size="icon-sm"
          variant="ghost"
          className="hidden @[340px]:inline-flex"
          onClick={rotateLeft}
          aria-label={t('chunk.rotateLeft')}
          title={t('chunk.rotateLeft')}
        >
          <RotateCcw className="size-3.5" />
        </Button>
        <Button
          size="icon-sm"
          variant="ghost"
          className="hidden @[340px]:inline-flex"
          onClick={rotateRight}
          aria-label={t('chunk.rotateRight')}
          title={t('chunk.rotateRight')}
        >
          <RotateCw className="size-3.5" />
        </Button>
        <Button
          size="sm"
          variant={showBoxes ? 'secondary' : 'outline'}
          className="gap-1 px-2 text-xs aria-pressed:text-[var(--dashboard-blue)] aria-pressed:border-[var(--dashboard-blue)]"
          disabled={!boxes.length && !pending}
          onClick={onToggle}
          aria-pressed={showBoxes}
          aria-label={t('chunk.boxes')}
          title={t('chunk.boxes')}
        >
          <Scan />
          <span className="hidden @[410px]:inline">{t('chunk.boxes')}</span>
        </Button>
      </div>
      <div
        className="flex-1 min-h-0 overflow-auto bg-bg-card py-3"
        ref={scroll}
      >
        {error && (
          <p role="alert" className="text-center">
            {t('fileManager.fileError')}
          </p>
        )}
        <div
          className="relative mx-auto"
          style={{ width: displayWidth }}
          onClick={handleClick}
          onMouseMove={handleMove}
          onMouseLeave={leave}
        >
          <div
            ref={canvas}
            className="relative [&_.page]:relative [&_.page]:overflow-hidden [&_canvas]:block"
          />
          {viewport?.page === current &&
            !error &&
            pageBoxes.map((b) => {
              const selected = b.id === active?.id;
              const focused = selected && b.part === active?.part;
              const highlight = selected || b.id === hover;
              if (!showBoxes && !highlight) return null;
              const projected = projectBox(
                b,
                viewport.width,
                viewport.height,
                rotation,
              );
              return (
                <span
                  key={b.id + '-' + b.part}
                  ref={focused ? target : undefined}
                  aria-hidden
                  className={cn(
                    'pointer-events-none absolute z-[3] border border-[var(--dashboard-blue)] scroll-m-6',
                    b.type === 'table' && 'border-state-success',
                    b.type === 'image' && 'border-state-warning',
                    b.excluded && !highlight && 'border-dashed opacity-60',
                    highlight &&
                      'bg-[color-mix(in_srgb,var(--dashboard-blue)_16%,transparent)] border-[var(--dashboard-blue)]',
                    focused && 'border-2',
                  )}
                  style={{
                    left: projected.left + '%',
                    top: projected.top + '%',
                    width: projected.width + '%',
                    height: projected.height + '%',
                  }}
                />
              );
            })}
          {candidateMenu && viewport?.page === current && !error && (
            <div
              role="dialog"
              aria-label={t('chunk.chooseCandidate')}
              onClick={stopMenuPropagation}
              onMouseMove={stopMenuPropagation}
              style={{
                left: candidateMenu.x + '%',
                top: candidateMenu.y + '%',
              }}
              className="absolute z-20 w-64 max-w-[90%] -translate-x-1/2 rounded-lg border border-border-button bg-bg-base p-1.5 shadow-lg"
            >
              <div className="flex items-center justify-between gap-2 px-2 py-1 text-xs font-medium text-text-secondary">
                <span>{t('chunk.chooseCandidate')}</span>
                <Button
                  size="icon-xs"
                  variant="ghost"
                  aria-label={t('common.close')}
                  onClick={closeCandidates}
                >
                  <X className="size-3.5" />
                </Button>
              </div>
              <div className="flex max-h-56 flex-col gap-0.5 overflow-y-auto">
                {candidateMenu.items.map((box, i) => {
                  const snippet = previews[box.id];
                  const typeLabel = t(
                    'chunk.docType.' + (box.type || 'other'),
                    {
                      defaultValue: t('chunk.docType.other'),
                    },
                  );
                  return (
                    <Button
                      key={box.id}
                      type="button"
                      variant="ghost"
                      size="auto"
                      value={i}
                      onClick={choose}
                      className="flex h-auto w-full flex-col items-start gap-0.5 rounded px-2 py-1.5 text-left font-normal"
                    >
                      <span className="flex w-full items-center gap-1.5 text-xs font-medium text-text-primary">
                        <span
                          className={cn(
                            'size-2 shrink-0 rounded-full bg-[var(--dashboard-blue)]',
                            box.type === 'table' && 'bg-state-success',
                            box.type === 'image' && 'bg-state-warning',
                          )}
                        />
                        <span>#{String(box.index + 1).padStart(2, '0')}</span>
                        <span>{typeLabel}</span>
                        {box.excluded && (
                          <span className="text-text-secondary">
                            {t('chunk.excluded')}
                          </span>
                        )}
                      </span>
                      {snippet && (
                        <span className="w-full truncate text-[11px] text-text-secondary">
                          {snippet}
                        </span>
                      )}
                    </Button>
                  );
                })}
              </div>
            </div>
          )}
        </div>
      </div>
      <footer className="flex h-12 shrink-0 items-center gap-2 overflow-x-auto whitespace-nowrap border-t border-border-button px-3 text-xs text-text-secondary">
        {pending ? (
          <Spin size="small" />
        ) : failed ? (
          t('chunk.indexFailed')
        ) : active && active.page === current ? (
          <>
            <span className="me-auto">
              #{String(active.index + 1).padStart(2, '0')} · {t('chunk.source')}{' '}
              {active.part + 1} / {parts.length}
            </span>
            {parts.length > 1 && (
              <>
                <Button size="xs" variant="ghost" onClick={step} value="-1">
                  {t('chunk.prevSource')}
                </Button>
                <Button size="xs" variant="ghost" onClick={step} value="1">
                  {t('chunk.nextSource')}
                </Button>
              </>
            )}
          </>
        ) : (
          t('chunk.pageNumber', { page: current })
        )}
      </footer>
    </>
  );
}
