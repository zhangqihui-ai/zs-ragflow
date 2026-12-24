export type Source = {
  index: number;
  markdown: string;
  page?: number;
  positions?: number[][];
};

export type FieldResult = {
  name: string;
  value: unknown;
  block?: number;
  quote?: string;
  source?: Source;
  match?: 'exact' | 'partial' | 'unverified';
  edited?: boolean;
  explanation?: string;
  candidates?: FieldResult[];
  pages?: number[];
  resolved?: boolean;
  details?: FieldResult[];
  item_blocks?: number[];
};

export const Grades = {
  exact: '精确匹配',
  partial: '部分匹配',
  unverified: '未验证',
};

export function conflictSummary(field: FieldResult) {
  return [field, ...(field.details ?? [])]
    .flatMap((entry) => {
      if (!entry.candidates?.length) return [];
      const values = entry.candidates.map((candidate) => {
        const pages = candidate.pages?.length
          ? '（第 ' + candidate.pages.join('、') + ' 页）'
          : '';
        return JSON.stringify(candidate.value) + pages;
      });
      const name = entry === field ? field.name : field.name + '.' + entry.name;
      return [
        name +
          (entry.resolved ? ' 已核对：' : ' 待核对：') +
          values.join(' / '),
      ];
    })
    .join('；');
}

export function hasConflict(field: FieldResult): boolean {
  return Boolean(
    (field.candidates?.length && !field.resolved) ||
    field.details?.some((item) => item.candidates?.length && !item.resolved),
  );
}

export function normalizeResult<T extends { fields?: FieldResult[] }>(
  result: T,
) {
  const fields = Array.isArray(result.fields) ? result.fields : [];
  for (const field of fields) {
    if (field.source && !field.match) {
      const legacyQuote = field.quote;
      if (!legacyQuote || !field.source.markdown?.includes(legacyQuote))
        field.quote = undefined;
      field.match = 'unverified';
    }
  }
  return { ...result, fields };
}

// Preserve the top-level field indices used by existing PDF links. Additional
// highlights have their own indices and map back to the containing field.
export function traceLocations(fields: FieldResult[]) {
  const locations = new Map<
    Source,
    { index: number; fieldIndex: number; label: string }
  >();
  let next = fields.length;
  fields.forEach((field, fieldIndex) => {
    function add(value: FieldResult, label: string, index: number) {
      if (value.source && !locations.has(value.source))
        locations.set(value.source, { index, fieldIndex, label });
    }
    add(field, field.name, fieldIndex);
    field.candidates?.forEach((c) => add(c, field.name, next++));
    field.details?.forEach((d, i) => {
      const label = field.name + ' · ' + (d.name || '第 ' + (i + 1) + ' 项');
      add(d, label, next++);
      d.candidates?.forEach((c) => add(c, label, next++));
    });
  });
  const blocks = Array.from(locations, ([source, loc]) => ({
    ...source,
    index: loc.index,
    markdown: loc.label,
  }));
  return { locations, blocks };
}

function choose(field: FieldResult, value: unknown): FieldResult {
  const candidate = field.candidates?.find((c) => Object.is(c.value, value));
  return {
    ...field,
    value,
    edited: field.edited || !Object.is(field.value, value),
    resolved: field.candidates?.length ? true : undefined,
    ...(candidate
      ? {
          quote: candidate.quote,
          block: candidate.block,
          source: candidate.source ? { ...candidate.source } : undefined,
          explanation: candidate.explanation,
          match: candidate.match,
        }
      : { match: field.source ? 'unverified' : field.match }),
  };
}

export function revise(
  field: FieldResult,
  value: unknown,
  member?: string,
): FieldResult {
  const next = choose(field, value);
  if (Array.isArray(value)) {
    next.item_blocks = undefined;
    next.details = value.map((entry, i) => {
      const old = field.details?.[i];
      return old && JSON.stringify(old.value) === JSON.stringify(entry)
        ? old
        : { name: '', value: entry, match: 'unverified' };
    });
  } else if (value && typeof value === 'object') {
    next.details = field.details?.map((d) => {
      const item = (value as Record<string, unknown>)[d.name];
      return member === d.name || !Object.is(item, d.value)
        ? choose(d, item)
        : d;
    });
  } else if (value == null) {
    next.details = undefined;
    next.item_blocks = undefined;
  }
  return next;
}
