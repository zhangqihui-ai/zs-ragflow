import message from '@/components/ui/message';
import type { useFetchNextChunkList } from '@/hooks/use-chunk-request';
import { useMemoizedFn } from 'ahooks';
import { useLayoutEffect, useMemo, useRef, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { chunkSnippet, documentBoxes, type SourceBox } from './locations';

export type PendingJumpConfirm = {
  box: SourceBox;
  kind: 'changePage' | 'clearFilters' | 'clearChecked';
};

export function useSourceNavigation(
  query: ReturnType<typeof useFetchNextChunkList>,
  pdf: boolean,
  focus: boolean,
  citedId: string,
  checked: boolean,
  clearType: () => void,
) {
  const { t } = useTranslation();
  const {
    locations,
    documentLocations,
    locationsLoading,
    locationsError,
    isPlaceholderData,
    pagination,
    data: { data: results = [] },
  } = query;
  const current = citedId ? 1 : (pagination.current ?? 1);
  const size = pagination.pageSize ?? 50;
  const offset = (current - 1) * size;
  const [linked, setLinked] = useState(true);
  const [explicitBoxes, setExplicitBoxes] = useState<boolean>();
  const showBoxes = explicitBoxes ?? focus;
  const [pages, setPages] = useState(0);
  const [page, setPage] = useState(1);
  const [selected, setSelected] = useState('');
  const [hover, setHover] = useState('');
  const [source, setSource] = useState<{ id: string; part: number }>();
  const [scrollTarget, setScrollTarget] = useState<{ id: string }>();
  const [confirmJump, setConfirmJump] = useState<PendingJumpConfirm | null>(
    null,
  );
  const pending = useRef<SourceBox>();
  const pendingPage = useRef<number>();
  const boxes = useMemo(
    () =>
      pdf
        ? documentBoxes(
            locations ?? results,
            locations ? 0 : offset,
            documentLocations,
          ).filter((b) => !pages || b.page <= pages)
        : [],
    [pdf, locations, results, offset, pages, documentLocations],
  );
  const previews = useMemo(() => {
    const map: Record<string, string> = {};
    for (const row of results) {
      const snippet = chunkSnippet(row.content_with_weight);
      if (snippet) map[row.chunk_id] = snippet;
    }
    return map;
  }, [results]);
  const active = useMemo(
    () => boxes.find((b) => b.id === source?.id && b.part === source.part),
    [boxes, source],
  );
  const rowKey = results.map((row) => row.chunk_id).join(',');

  const applyBoxSelection = useMemoizedFn((box: SourceBox) => {
    pendingPage.current = undefined;
    if (linked) {
      const targetPage = Math.floor(box.index / size) + 1;
      if (box.excluded || current !== targetPage) {
        if (box.excluded) {
          query.clearFilters();
          clearType();
        }
        pending.current = box;
        pagination.onChange?.(targetPage, size);
      }
      setSelected(box.id);
      setScrollTarget({ id: box.id });
    }
    setPage(box.page);
    setSource(box);
  });

  const selectRow = useMemoizedFn((id: string, locate = false) => {
    pendingPage.current = undefined;
    setConfirmJump(null);
    setScrollTarget(undefined);
    setSelected(id);
    if ((!linked && !locate) || !pdf) return;
    const box = boxes.find((b) => b.id === id);
    setSource(box);
    if (box) setPage(box.page);
    else if (id) message.info(t('chunk.noSource'));
  });

  const selectBox = useMemoizedFn((box: SourceBox) => {
    pendingPage.current = undefined;
    if (linked) {
      const targetPage = Math.floor(box.index / size) + 1;
      if (box.excluded) {
        setConfirmJump({
          box,
          kind: checked ? 'clearChecked' : 'clearFilters',
        });
        return;
      }
      if (current !== targetPage && checked) {
        setConfirmJump({ box, kind: 'changePage' });
        return;
      }
    }
    applyBoxSelection(box);
  });

  const confirmPendingJump = useMemoizedFn(() => {
    if (!confirmJump) return;
    const { box } = confirmJump;
    setConfirmJump(null);
    applyBoxSelection(box);
  });

  const cancelPendingJump = useMemoizedFn(() => {
    setConfirmJump(null);
  });

  // Validate an indexed jump against the actual response, including when a
  // new ingestion changes the ordering while pagination is in flight.
  const reconcileRows = useMemoizedFn(() => {
    if (isPlaceholderData) return;
    const target = pending.current;
    pending.current = undefined;
    setHover('');
    if (target && results.some((row) => row.chunk_id === target.id)) return;
    if (target) message.info(t('chunk.positionChanged'));
    const id = citedId || results[0]?.chunk_id || '';
    setSelected(id);
    setScrollTarget(undefined);
    if (linked && pdf) {
      const box = boxes.find((b) => b.id === id);
      setSource(box);
      if (box) setPage(box.page);
    }
  });
  useLayoutEffect(() => {
    reconcileRows();
  }, [rowKey, isPlaceholderData, citedId, pdf, reconcileRows]);

  // The PDF can be ready before the other list pages' coordinates arrive.
  useLayoutEffect(() => {
    if (locationsLoading || !pendingPage.current) return;
    const box = boxes.find(
      (b) => !b.excluded && b.page === pendingPage.current,
    );
    pendingPage.current = undefined;
    if (!linked || !box) return;
    const targetPage = Math.floor(box.index / size) + 1;
    if (current !== targetPage && checked) {
      setSource(box);
    } else {
      applyBoxSelection(box);
    }
  }, [
    boxes,
    checked,
    current,
    linked,
    locationsLoading,
    size,
    applyBoxSelection,
  ]);

  function turn(next: number) {
    setConfirmJump(null);
    const box = linked && boxes.find((b) => !b.excluded && b.page === next);
    if (box) {
      const targetPage = Math.floor(box.index / size) + 1;
      // Never block manual PDF page turning or discard checked items.
      if (current !== targetPage && checked) {
        pendingPage.current = undefined;
        setPage(next);
        setSource(box);
      } else {
        applyBoxSelection(box);
      }
    } else {
      pendingPage.current = linked && locationsLoading ? next : undefined;
      setSource(undefined);
      setPage(next);
      if (linked && !checked) setSelected('');
    }
  }
  function toggleLink() {
    pendingPage.current = undefined;
    setConfirmJump(null);
    if (linked && !showBoxes) setSource(undefined);
    setLinked((v) => !v);
    setHover('');
  }
  function toggleBoxes() {
    if (showBoxes && !linked) setSource(undefined);
    setExplicitBoxes(!showBoxes);
    setHover('');
  }
  return {
    current,
    size,
    offset,
    selected,
    selectRow,
    scrollTarget,
    rowKey,
    pages,
    hover,
    linked,
    toggleLink,
    confirmJump,
    confirmPendingJump,
    cancelPendingJump,
    pdfProps: {
      page,
      boxes,
      previews,
      active,
      hover: linked ? hover : '',
      onHover: setHover,
      onSelect: selectBox,
      onTurn: turn,
      onLoad: setPages,
      onToggle: toggleBoxes,
      showBoxes,
      linked,
      pending: !!locationsLoading,
      failed: !!locationsError,
    },
  };
}
