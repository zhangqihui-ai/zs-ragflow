import { Button } from '@/components/ui/button';
import { Plus, Trash2 } from 'lucide-react';

export const control =
  'h-8 min-w-0 rounded-md border border-border-button bg-[var(--surface)] px-2 text-sm text-text-primary focus:border-[var(--dashboard-blue)] focus:outline-none';
export const bar =
  'flex flex-wrap shrink-0 items-center gap-2 border-b border-border-button px-3 py-2';
const types = {
  string: '文本',
  number: '数字',
  date: '日期',
  boolean: '布尔',
  object: '对象',
  array: '对象数组',
};
export type Field = {
  name: string;
  type: keyof typeof types;
  description?: string;
  required?: boolean;
  children?: Field[];
};
export const emptyField = (): Field => ({ name: '', type: 'string' });
const complex = (type: Field['type']) => type === 'object' || type === 'array';
export function validFields(rows: Field[], nested = false): boolean {
  return (
    Array.isArray(rows) &&
    rows.length > 0 &&
    rows.length <= 100 &&
    rows.every(
      (f) =>
        f &&
        typeof f.name === 'string' &&
        f.name.trim() &&
        f.name.trim() === f.name &&
        Object.hasOwn(types, f.type) &&
        (f.description === undefined || typeof f.description === 'string') &&
        (f.required === undefined || typeof f.required === 'boolean') &&
        (complex(f.type)
          ? !nested && validFields(f.children ?? [], true)
          : f.children === undefined),
    ) &&
    new Set(rows.map((f) => f.name)).size === rows.length
  );
}
const grid =
  'grid grid-cols-[minmax(92px,1fr)_100px_minmax(110px,1.5fr)_36px_28px] items-center gap-2';
export function FieldList({
  rows,
  change,
  nested = false,
}: {
  rows: Field[];
  change: (rows: Field[]) => void;
  nested?: boolean;
}) {
  return (
    <div
      className={
        nested ? 'ml-4 border-l border-border-button pl-3' : 'min-w-[460px]'
      }
    >
      {!nested && (
        <div
          className={grid + ' bg-bg-card px-3 py-2 text-xs text-text-secondary'}
        >
          <span>字段名称</span>
          <span>字段类型</span>
          <span>字段说明</span>
          <span>必填</span>
        </div>
      )}
      {rows.map((f, i) => {
        const patch = (diff: Partial<Field>) =>
          change(rows.map((r, j) => (i === j ? { ...r, ...diff } : r)));
        return (
          <div key={i} className="border-b border-border-button">
            <div className={grid + ' p-3'}>
              <input
                className={control}
                aria-label="字段名称"
                placeholder="字段名"
                value={f.name}
                onChange={(e) => patch({ name: e.target.value })}
              />
              <select
                className={control}
                aria-label="字段类型"
                value={f.type}
                onChange={(e) => {
                  const type = e.target.value as Field['type'];
                  patch({
                    type,
                    children: complex(type)
                      ? (f.children ?? [emptyField()])
                      : undefined,
                  });
                }}
              >
                {Object.entries(types).map(([k, v]) =>
                  nested && complex(k as Field['type']) ? null : (
                    <option key={k} value={k}>
                      {v}
                    </option>
                  ),
                )}
              </select>
              <input
                className={control}
                aria-label="字段说明"
                placeholder="填写含义或格式要求"
                value={f.description ?? ''}
                onChange={(e) => patch({ description: e.target.value })}
              />
              <input
                className="mx-auto size-4"
                aria-label="必填"
                type="checkbox"
                checked={!!f.required}
                onChange={(e) => patch({ required: e.target.checked })}
              />
              <Button
                size="xs"
                variant="ghost"
                aria-label="移除字段"
                onClick={() => change(rows.filter((_, j) => j !== i))}
              >
                <Trash2 size={14} />
              </Button>
            </div>
            {f.children && (
              <FieldList
                nested
                rows={f.children}
                change={(children) => patch({ children })}
              />
            )}
          </div>
        );
      })}
      <Button
        className="m-2"
        size="sm"
        variant="ghost"
        disabled={rows.length >= 100}
        onClick={() => change([...rows, emptyField()])}
      >
        <Plus size={15} />
        {nested ? '添加子字段' : '添加字段'}
      </Button>
    </div>
  );
}

export function matchesField(field: Field, value: unknown): boolean {
  if (value == null) return !field.required;
  if (field.type === 'array')
    return (
      Array.isArray(value) &&
      (!field.required || value.length > 0) &&
      value.every((row) =>
        matchesField({ ...field, type: 'object', required: true }, row),
      )
    );
  if (field.type === 'object') {
    if (typeof value !== 'object' || Array.isArray(value)) return false;
    return !!field.children?.every((child) =>
      matchesField(
        child,
        Object.hasOwn(value, child.name)
          ? (value as Record<string, unknown>)[child.name]
          : null,
      ),
    );
  }
  return typeof value === (field.type === 'date' ? 'string' : field.type);
}
