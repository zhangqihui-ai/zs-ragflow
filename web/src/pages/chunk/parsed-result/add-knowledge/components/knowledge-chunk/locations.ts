import type { IChunkLocation } from '@/hooks/use-chunk-request';

export type SourceBox = {
  id: string;
  type: IChunkLocation['doc_type_kwd'];
  page: number;
  left: number;
  right: number;
  top: number;
  bottom: number;
  part: number;
  index: number;
  excluded?: boolean;
};

// Go stores PDF coordinates as [1-based page, left, right, top, bottom].
// Spreadsheet tuples carry cell ranges and never enter this conversion.
export function sourceBoxes(rows: IChunkLocation[], offset = 0) {
  const boxes: SourceBox[] = [];
  rows.forEach((row, i) => {
    if (!Array.isArray(row.positions)) return;
    let part = 0;
    for (const pos of row.positions) {
      if (
        !Array.isArray(pos) ||
        pos.length !== 5 ||
        !pos.every(Number.isFinite)
      )
        continue;
      const [page, left, right, top, bottom] = pos;
      if (
        !Number.isInteger(page) ||
        page < 1 ||
        left < 0 ||
        top < 0 ||
        right <= left ||
        bottom <= top
      )
        continue;
      boxes.push({
        id: row.chunk_id,
        type: row.doc_type_kwd,
        page,
        left,
        right,
        top,
        bottom,
        index: offset + i,
        part: part++,
      });
    }
  });
  return boxes;
}

export function documentBoxes(
  rows: IChunkLocation[],
  offset: number,
  all?: IChunkLocation[],
) {
  const matches = sourceBoxes(rows, offset);
  if (!all) return matches;
  const ids = new Set(rows.map((row) => row.chunk_id));
  for (const box of sourceBoxes(all)) {
    if (!ids.has(box.id)) matches.push({ ...box, excluded: true });
  }
  return matches;
}

export function boxAt(boxes: SourceBox[], x: number, y: number) {
  // A table and its caption may overlap. Prefer the more specific hit.
  return boxes
    .filter((b) => x >= b.left && x <= b.right && y >= b.top && y <= b.bottom)
    .sort(
      (a, b) =>
        (a.right - a.left) * (a.bottom - a.top) -
        (b.right - b.left) * (b.bottom - b.top),
    );
}

export type RotationAngle = 0 | 90 | 180 | 270;

export type ProjectedRect = {
  left: number;
  top: number;
  width: number;
  height: number;
};

export function normalizeRotation(angle: number): RotationAngle {
  const normalized = ((angle % 360) + 360) % 360;
  if (normalized === 90 || normalized === 180 || normalized === 270) {
    return normalized;
  }
  return 0;
}

export function projectBox(
  box: Pick<SourceBox, 'left' | 'right' | 'top' | 'bottom'>,
  pageWidth: number,
  pageHeight: number,
  rotation: RotationAngle = 0,
): ProjectedRect {
  const l = Math.max(0, Math.min(1, box.left / pageWidth));
  const r = Math.max(l, Math.min(1, box.right / pageWidth));
  const t = Math.max(0, Math.min(1, box.top / pageHeight));
  const b = Math.max(t, Math.min(1, box.bottom / pageHeight));

  let left = l;
  let right = r;
  let top = t;
  let bottom = b;

  if (rotation === 90) {
    left = 1 - b;
    right = 1 - t;
    top = l;
    bottom = r;
  } else if (rotation === 180) {
    left = 1 - r;
    right = 1 - l;
    top = 1 - b;
    bottom = 1 - t;
  } else if (rotation === 270) {
    left = t;
    right = b;
    top = 1 - r;
    bottom = 1 - l;
  }

  return {
    left: left * 100,
    top: top * 100,
    width: (right - left) * 100,
    height: (bottom - top) * 100,
  };
}

export function unprojectPoint(
  relX: number,
  relY: number,
  pageWidth: number,
  pageHeight: number,
  rotation: RotationAngle = 0,
): { x: number; y: number } {
  let u = relX;
  let v = relY;
  if (rotation === 90) {
    u = relY;
    v = 1 - relX;
  } else if (rotation === 180) {
    u = 1 - relX;
    v = 1 - relY;
  } else if (rotation === 270) {
    u = 1 - relY;
    v = relX;
  }
  return { x: u * pageWidth, y: v * pageHeight };
}

export function chunkSnippet(content?: string, maxLength = 36) {
  if (!content) return '';
  const text = content
    .replace(/<[^>]+>/g, ' ')
    .replace(/\s+/g, ' ')
    .trim();
  if (text.length <= maxLength) return text;
  return text.slice(0, maxLength).trimEnd() + '…';
}
