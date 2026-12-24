import { hasConflict, type FieldResult } from './review';
import { useLayoutEffect, useState } from 'react';

type FieldValue = FieldResult;
type Target = { name: string; seq: number };
export const Filters = ['全部', '待补全', '冲突', '已修订'] as const;
export type Filter = (typeof Filters)[number];

export function useFieldScroll(
  target: Target | undefined,
  refs: { current: Map<string, HTMLDivElement> },
) {
  const seq = target?.seq;
  const name = target?.name;
  useLayoutEffect(() => {
    if (!name) return;
    const frame = requestAnimationFrame(() => {
      refs.current
        .get(name)
        ?.scrollIntoView({ behavior: 'smooth', block: 'center' });
    });
    return () => cancelAnimationFrame(frame);
  }, [name, seq, refs]);
}

export function useResultRows<T extends FieldValue>(
  fields: T[],
  invalid: T[],
  target?: Target,
) {
  const [filter, setFilter] = useState<Filter>('全部');
  const [hide, setHide] = useState(false);
  const [view, setView] = useState('字段详情');
  const issues = new Set(invalid);
  const pending = new Set(
    fields.filter((field) => field.value == null || issues.has(field)),
  );
  const counts = {
    全部: fields.length,
    待补全: pending.size,
    冲突: fields.filter(hasConflict).length,
    已修订: fields.filter((field) => field.edited).length,
  };

  // Reverse navigation from the PDF must reveal a row even when filtered out.
  const targetSequence = target?.seq;
  useLayoutEffect(() => {
    if (targetSequence === undefined) return;
    setView('字段详情');
    setFilter('全部');
    setHide(false);
  }, [targetSequence]);

  const rows = fields
    .map((v, fieldIndex) => ({ v, fieldIndex }))
    .filter(({ v }) => {
      if (filter === '待补全') return pending.has(v);
      if (filter === '冲突') return hasConflict(v);
      if (hide && v.value == null) return false;
      return filter === '全部' || v.edited;
    });

  return {
    rows,
    counts,
    filter,
    setFilter,
    view,
    setView,
    hide,
    setHide,
    extracted: fields.filter((field) => field.value != null).length,
    invalidCount: invalid.length,
  };
}
