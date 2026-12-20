import {
  boxAt,
  chunkSnippet,
  documentBoxes,
  normalizeRotation,
  projectBox,
  sourceBoxes,
  unprojectPoint,
  type RotationAngle,
} from './locations';

describe('PDF chunk sources', () => {
  it('keeps the filtered rank for matches and the original offset for excluded chunks', () => {
    const rows = ['a', 'b', 'c'].map((chunk_id) => ({
      chunk_id,
      positions: [[1, 0, 5, 1, 6]],
    }));
    const boxes = documentBoxes([rows[2], rows[0]], 0, rows);
    expect(boxes.map((b) => [b.id, b.index, !!b.excluded])).toEqual([
      ['c', 0, false],
      ['a', 1, false],
      ['b', 1, true],
    ]);
  });
  it('keeps list indices and source order across pages and unlocated rows', () => {
    const boxes = sourceBoxes(
      [
        { chunk_id: 'manual', positions: [] },
        {
          chunk_id: 'report',
          positions: [
            [5, 4, 12, 40, 55],
            [6, 3, 15, 8, 12],
          ],
        },
      ],
      10,
    );
    expect(
      boxes.map(({ id, page, index, part }) => [id, page, index, part]),
    ).toEqual([
      ['report', 5, 11, 0],
      ['report', 6, 11, 1],
    ]);
  });

  it('skips invalid tuples without leaving gaps in source numbering', () => {
    const boxes = sourceBoxes([
      {
        chunk_id: 'a',
        positions: [
          [0, 0, 10, 0, 1],
          [2, 0, 10, 20],
          [2, 0, 5, 10, 10],
          [1, 10, 2, 3, 4],
          [2, 3, 5, 2, NaN],
          [2, 0, 10, 0, 20],
        ],
      },
    ]);
    expect(boxes).toHaveLength(1);
    expect(boxes[0]).toMatchObject({ page: 2, part: 0, right: 10, bottom: 20 });
  });

  it('offers all overlapping matches, smallest region first', () => {
    const boxes = sourceBoxes([
      { chunk_id: 'table', positions: [[1, 10, 50, 20, 90]] },
      { chunk_id: 'title', positions: [[1, 15, 40, 20, 25]] },
    ]);
    expect(boxAt(boxes, 15, 20).map((b) => b.id)).toEqual(['title', 'table']);
    expect(boxAt(boxes, 40, 30)).toEqual([boxes[0]]);
    expect(boxAt(boxes, 9, 24)).toEqual([]);
  });

  it('builds clean plain-text snippets for candidate previews', () => {
    expect(
      chunkSnippet('<table><tr><th>基本数据</th><td>55.83</td></tr></table>'),
    ).toBe('基本数据 55.83');
    expect(chunkSnippet('a'.repeat(40), 10)).toBe('aaaaaaaaaa…');
    expect(chunkSnippet('')).toBe('');
  });

  it('projects boxes and unprojects clicks consistently across all 4 rotations', () => {
    const pageWidth = 600;
    const pageHeight = 800;
    const box = { left: 60, right: 300, top: 80, bottom: 240 };

    expect(normalizeRotation(-90)).toBe(270);
    expect(normalizeRotation(450)).toBe(90);

    const angles: RotationAngle[] = [0, 90, 180, 270];
    for (const angle of angles) {
      const rect = projectBox(box, pageWidth, pageHeight, angle);
      const centerRelX = (rect.left + rect.width / 2) / 100;
      const centerRelY = (rect.top + rect.height / 2) / 100;
      const pt = unprojectPoint(
        centerRelX,
        centerRelY,
        pageWidth,
        pageHeight,
        angle,
      );
      expect(pt.x).toBeCloseTo(180, 6);
      expect(pt.y).toBeCloseTo(160, 6);
    }

    // Spot-check 90deg clockwise: l=0.1, r=0.5, t=0.1, b=0.3 -> left=70%, top=10%, width=20%, height=40%
    const r90 = projectBox(box, pageWidth, pageHeight, 90);
    expect(r90.left).toBeCloseTo(70, 6);
    expect(r90.top).toBeCloseTo(10, 6);
    expect(r90.width).toBeCloseTo(20, 6);
    expect(r90.height).toBeCloseTo(40, 6);

    // Spot-check 270deg clockwise: left=10%, top=50%, width=20%, height=40%
    const r270 = projectBox(box, pageWidth, pageHeight, 270);
    expect(r270.left).toBeCloseTo(10, 6);
    expect(r270.top).toBeCloseTo(50, 6);
    expect(r270.width).toBeCloseTo(20, 6);
    expect(r270.height).toBeCloseTo(40, 6);
  });
});
