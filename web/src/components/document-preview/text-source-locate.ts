// Map the match back to offsets in the original file, including paragraph
// separators and indentation that may have changed during ingestion.
export function findTextSourceRange(source: string, chunk: string) {
  const text = chunk.trim();
  if (!text) return;

  const exactStart = source.indexOf(text);
  if (exactStart >= 0) {
    if (source.indexOf(text, exactStart + 1) === -1) {
      return { start: exactStart, end: exactStart + text.length };
    }
    return;
  }

  const compactText = text.replace(/\s+/gu, '');
  const compactSource = source.replace(/\s+/gu, '');
  const compactStart = compactSource.indexOf(compactText);
  if (
    compactStart < 0 ||
    compactSource.indexOf(compactText, compactStart + 1) !== -1
  ) {
    return;
  }

  const compactEnd = compactStart + compactText.length;
  let offset = 0;
  let start = 0;
  for (const run of source.matchAll(/\S+/gu)) {
    const nextOffset = offset + run[0].length;
    if (offset <= compactStart && compactStart < nextOffset) {
      start = run.index + compactStart - offset;
    }
    if (compactEnd <= nextOffset) {
      return { start, end: run.index + compactEnd - offset };
    }
    offset = nextOffset;
  }
}
