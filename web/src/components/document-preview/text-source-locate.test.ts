import { findTextSourceRange } from './text-source-locate';

it('locates a cited passage late in a text document and retains its context', () => {
  const before = '第一回\r\n　　玄德幼时。\r\n'.repeat(1_000);
  const passage = '每日每时，变化无端。\r\n\r\n　　临去之时，曾分付老夫道。';
  const after = '\r\n后有东吴大将迷于阵中。';
  const source = before + passage + after;
  const range = findTextSourceRange(
    source,
    '每日每时，变化无端。\n临去之时，曾分付老夫道。',
  );
  expect(range).toEqual({
    start: before.length,
    end: before.length + passage.length,
  });
});

it('prefers an exact occurrence over a whitespace-normalized equivalent', () => {
  expect(findTextSourceRange('甲　乙。\n甲乙。', '甲乙。')).toEqual({
    start: 5,
    end: 8,
  });
});

it.each(['甲乙。', '甲 乙。', '改写后的文本', '　\n'])(
  'leaves the preview in place when %j has no unique match',
  (chunk) => {
    expect(findTextSourceRange('甲乙。\n甲乙。', chunk)).toBeUndefined();
  },
);
