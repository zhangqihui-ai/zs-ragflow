import {
  cellText,
  chunkTableRows,
  matchTableRows,
  rowKey,
} from './table-source-locate';
import { findTextSourceRange } from './text-source-locate';

const ParagraphSelector = '[data-docx-paragraph-host="true"]';
const NumberingSelector = '[data-docx-numbering-label]';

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
    // A form control (for example a checkbox in a symbol font) can render
    // differently from its extracted value. Require both adjacent rows and
    // the field label to agree before including that row.
    const keys = wanted.map(rowKey);
    const neighbors = new Map<string, number>();
    for (let i = 1; i < wanted.length - 1; i++) {
      const key = JSON.stringify([keys[i - 1], wanted[i][0], keys[i + 1]]);
      neighbors.set(key, neighbors.has(key) ? -1 : i);
    }
    return source.map((row, i) => {
      if (!row.label || !i || i === source.length - 1) return row;
      const index = neighbors.get(
        JSON.stringify([source[i - 1].key, row.label, source[i + 1].key]),
      );
      if (index === undefined || index < 0 || wanted[index].length < 2)
        return row;
      return { ...row, key: keys[index] };
    });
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
