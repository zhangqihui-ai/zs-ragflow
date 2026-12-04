import { findTextSourceRange } from './text-source-locate';

const ParagraphSelector = '[data-docx-paragraph-host="true"]';
const NumberingSelector = '[data-docx-numbering-label]';

export function locateDocxSource(viewer: HTMLElement, chunk: string) {
  const blocks = Array.from(viewer.querySelectorAll(ParagraphSelector));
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
      ) {
        continue;
      }
      const start = source.length;
      source += node.data;
      runs.push({ node, start, end: source.length });
    }
    source += '\n';
  }

  const pieces = getChunkTextPieces(chunk);
  let match = findTextSourceRange(source, pieces.join('\n'));
  if (!match) {
    // Chunk headings and table captions may have been inserted by ingestion.
    // Match a distinctive paragraph/row when the whole chunk cannot match.
    const anchors = pieces
      .filter((piece) => piece.replace(/\s+/gu, '').length >= 10)
      .sort((left, right) => right.length - left.length)
      .slice(0, 8);
    for (const anchor of anchors) {
      match =
        findTextSourceRange(source, anchor.slice(0, 96)) ??
        findTextSourceRange(source, anchor.slice(0, 40));
      if (match) break;
    }
  }
  if (!match) return;

  const { start: startOffset, end: endOffset } = match;
  const start = runs.find(
    (run) => run.start <= startOffset && run.end > startOffset,
  );
  const end = runs.find((run) => run.start < endOffset && run.end >= endOffset);
  if (!start || !end) return;

  const range = document.createRange();
  range.setStart(start.node, startOffset - start.start);
  range.setEnd(end.node, endOffset - end.start);
  return range;
}

function getChunkTextPieces(chunk: string) {
  if (/<table\b/i.test(chunk)) {
    const template = document.createElement('template');
    template.innerHTML = chunk;
    const rows = Array.from(template.content.querySelectorAll('table tr'));
    if (rows.length) {
      return rows.map((row) => row.textContent?.trim() ?? '').filter(Boolean);
    }
  }
  return chunk
    .split(/\r?\n/)
    .map((line) => line.trim().replace(/^#{1,6}\s+/u, ''))
    .filter(Boolean);
}
