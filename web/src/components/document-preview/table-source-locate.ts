// Preserve numeric separators and signs while ignoring layout and font glyphs.
export function cellText(value: unknown) {
  return String(value ?? '')
    .normalize('NFKC')
    .replace(/[\s\u200b\u00ad\uE000-\uF8FF☐☑□]/gu, '');
}

function splitMarkdownPipeRow(line: string) {
  const inner = line.slice(1, -1);
  const cells: string[] = [];
  let current = '';
  for (let i = 0; i < inner.length; i++) {
    if (inner[i] === '\\' && inner[i + 1] === '|') {
      current += '|';
      i += 1;
      continue;
    }
    if (inner[i] === '|') {
      cells.push(current);
      current = '';
      continue;
    }
    current += inner[i];
  }
  cells.push(current);
  return cells;
}

function parseMarkdownTableRows(chunk: string) {
  const lines = chunk
    .split(/\r?\n/)
    .map((line) => line.trim())
    .filter((line) => line.startsWith('|') && line.endsWith('|'));
  if (lines.length < 2) return [];
  const delimiterIndex = lines.findIndex((line) =>
    /^\|(?:\s*:?-{3,}:?\s*\|)+$/.test(line),
  );
  if (delimiterIndex < 1) return [];
  return lines
    .filter((_, idx) => idx !== delimiterIndex)
    .map((line) =>
      splitMarkdownPipeRow(line).map((cell) =>
        cellText(cell.replace(/<br\s*\/?>/gi, ' ')),
      ),
    )
    .filter((row) => row.some(Boolean));
}

export function chunkTableRows(chunk: string) {
  if (/<table\b/i.test(chunk)) {
    const template = document.createElement('template');
    template.innerHTML = chunk;
    return Array.from(
      template.content.querySelectorAll<HTMLTableRowElement>('table tr'),
      (row) => Array.from(row.cells, (cell) => cellText(cell.textContent)),
    ).filter((row) => row.some(Boolean));
  }
  return parseMarkdownTableRows(chunk);
}

// Merged cells can introduce empty placeholders. Keep nonempty cell boundaries
// so, for example, [1, 23] cannot match [12, 3].
export function rowKey(cells: string[]) {
  return JSON.stringify(cells.filter(Boolean));
}

export type SourceRow<T> = { key: string; value: T };

// Resolve repeated rows only when the surrounding matches disambiguate them.
// A chunk may repeat an earlier header or omit intervening rows.
export function matchTableRows<T>(
  wanted: string[][],
  tables: SourceRow<T>[][],
) {
  const keys = wanted.map(rowKey);
  let best: T[] = [];
  let tied = false;
  for (const rows of tables) {
    const present = new Set(rows.map((row) => row.key));
    const targets = keys.filter((key) => present.has(key));
    if (!targets.length) continue;
    const indices: number[] = [];
    let cursor = 0;
    for (const key of targets) {
      while (cursor < rows.length && rows[cursor].key !== key) cursor++;
      if (cursor === rows.length) break;
      indices.push(cursor++);
    }
    if (indices.length !== targets.length) continue;
    cursor = rows.length - 1;
    for (let i = targets.length - 1; i >= 0; i--) {
      while (cursor >= 0 && rows[cursor].key !== targets[i]) cursor--;
      if (cursor !== indices[i]) indices[i] = -1;
      cursor--;
    }
    const hits = indices.filter((i) => i >= 0).map((i) => rows[i].value);
    if (hits.length > best.length) {
      best = hits;
      tied = false;
    } else if (hits.length === best.length) tied = true;
  }
  return tied ? [] : best;
}
