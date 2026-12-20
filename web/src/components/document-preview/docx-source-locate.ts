import {
  cellText,
  chunkTableRows,
  matchTableRows,
  rowKey,
} from './table-source-locate';
import { findTextSourceRange } from './text-source-locate';

const ParagraphSelector = '[data-docx-paragraph-host="true"]';
const NumberingSelector = '[data-docx-numbering-label]';

function alignExactAnchors(
  wantedKeys: string[],
  source: Array<{ key: string; label?: string; value: HTMLTableRowElement[] }>,
) {
  const present = new Set(source.map((row) => row.key));
  const wantedIndices: number[] = [];
  for (let wi = 0; wi < wantedKeys.length; wi++) {
    if (present.has(wantedKeys[wi])) wantedIndices.push(wi);
  }
  if (wantedIndices.length < 2) return [];

  const forward: number[] = [];
  let cursor = 0;
  for (const wi of wantedIndices) {
    while (cursor < source.length && source[cursor].key !== wantedKeys[wi]) {
      cursor++;
    }
    if (cursor === source.length) return [];
    forward.push(cursor++);
  }

  const anchors: Array<{ sourceIndex: number; wantedIndex: number }> = [];
  cursor = source.length - 1;
  for (let k = wantedIndices.length - 1; k >= 0; k--) {
    const wi = wantedIndices[k];
    while (cursor >= 0 && source[cursor].key !== wantedKeys[wi]) {
      cursor--;
    }
    if (cursor === forward[k]) {
      anchors.push({ sourceIndex: cursor, wantedIndex: wi });
    }
    cursor--;
  }
  anchors.reverse();
  return anchors;
}

function locateTable(viewer: HTMLElement, wanted: string[][]) {
  // The renderer splits a single table across page trees. Its logical row
  // indices survive pagination, including rows sliced across a page break.
  const tables = new Map<string, Map<string, HTMLTableRowElement[]>>();
  viewer.querySelectorAll('table').forEach((table, index) => {
    for (const row of Array.from(table.rows)) {
      const id = row.dataset.docxTableIndex ?? 'table-' + index;
      const rows = tables.get(id) ?? new Map<string, HTMLTableRowElement[]>();
      tables.set(id, rows);
      const key = row.dataset.docxRowIndex ?? String(row.rowIndex);
      const parts = rows.get(key) ?? [];
      parts.push(row);
      rows.set(key, parts);
    }
  });
  const keys = wanted.map(rowKey);
  const sources = Array.from(tables.values(), (rows) => {
    const source = Array.from(rows.values(), (parts) => {
      const cells = new Map<number, string>();
      for (const part of parts) {
        for (const cell of Array.from(part.cells)) {
          const text = cellText(cell.textContent);
          const previous = cells.get(cell.cellIndex) ?? '';
          if (previous !== text) cells.set(cell.cellIndex, previous + text);
        }
      }
      return {
        key: rowKey(Array.from(cells.values())),
        label: cells.get(0),
        value: parts,
      };
    });
    // Form controls (for example Wingdings/Symbol checkboxes) can render
    // differently from extracted glyphs, sometimes across multiple consecutive
    // rows. Bridge any gap between two unambiguous exact anchors when the row
    // count and every intervening row's field label match.
    const next = source.map((row) => ({ ...row }));
    const anchors = alignExactAnchors(keys, next);
    for (let i = 0; i < anchors.length - 1; i++) {
      const prev = anchors[i];
      const after = anchors[i + 1];
      const gap = after.sourceIndex - prev.sourceIndex;
      if (gap <= 1 || gap !== after.wantedIndex - prev.wantedIndex) continue;
      let allLabelsMatch = true;
      for (let offset = 1; offset < gap; offset++) {
        const sRow = next[prev.sourceIndex + offset];
        const wRow = wanted[prev.wantedIndex + offset];
        if (!sRow.label || wRow.length < 2 || sRow.label !== wRow[0]) {
          allLabelsMatch = false;
          break;
        }
      }
      if (!allLabelsMatch) continue;
      for (let offset = 1; offset < gap; offset++) {
        next[prev.sourceIndex + offset].key = keys[prev.wantedIndex + offset];
      }
    }
    return next;
  });
  return matchTableRows(wanted, sources).flatMap((parts) =>
    parts.flatMap((row) => Array.from(row.cells)),
  );
}

export function locateDocxSource(viewer: HTMLElement, chunk: string) {
  const table = chunkTableRows(chunk);
  if (table.length) return { cells: locateTable(viewer, table), ranges: [] };
  const blocks = viewer.querySelectorAll(ParagraphSelector);
  const runs: { node: Text; start: number; end: number }[] = [];
  let source = '';
  for (const block of blocks) {
    const walker = document.createTreeWalker(block, NodeFilter.SHOW_TEXT);
    for (let next = walker.nextNode(); next; next = walker.nextNode()) {
      const node = next as Text;
      const parent = node.parentElement;
      if (
        parent?.closest(ParagraphSelector) !== block ||
        parent.closest(NumberingSelector)
      )
        continue;
      const start = source.length;
      source += node.data;
      runs.push({ node, start, end: source.length });
    }
    source += '\n';
  }
  const pieces = chunk
    .split(/\r?\n/)
    .map((line) => line.trim().replace(/^#{1,6}\s+/u, ''))
    .filter(Boolean);
  const full = findTextSourceRange(source, pieces.join('\n'));
  const matches = full
    ? [full]
    : pieces.map((piece) => findTextSourceRange(source, piece));
  const ranges: Range[] = [];
  for (const match of matches) {
    if (!match) continue;
    const start = runs.find(
      (run) => run.start <= match.start && run.end > match.start,
    );
    const end = runs.find(
      (run) => run.start < match.end && run.end >= match.end,
    );
    if (!start || !end) continue;
    const range = document.createRange();
    range.setStart(start.node, match.start - start.start);
    range.setEnd(end.node, match.end - end.start);
    ranges.push(range);
  }
  return { cells: [], ranges };
}
