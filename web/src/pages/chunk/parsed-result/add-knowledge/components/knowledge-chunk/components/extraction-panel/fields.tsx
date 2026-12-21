import { Button } from '@/components/ui/button';
import { Checkbox } from '@/components/ui/checkbox';
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select';
import type { CheckedState } from '@radix-ui/react-checkbox';
import { Plus, Trash2 } from 'lucide-react';

export const control =
  'h-8 min-w-0 rounded-md border border-border-button bg-[var(--surface)] px-2.5 text-xs text-text-primary placeholder:text-text-disabled focus:border-text-primary focus:outline-none transition-colors';
export const bar =
  'flex flex-wrap shrink-0 items-center gap-2 border-b border-border-button bg-[var(--surface)] px-3 py-2';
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
// The editor starts with a few empty rows so the form is not sparse.
export const DEFAULT_FIELD_ROWS = 3;
export const defaultFields = (): Field[] =>
  Array.from({ length: DEFAULT_FIELD_ROWS }, emptyField);
// Untouched placeholder rows are ignored when extracting or saving.
const blankField = (f: Field) =>
  !f.name.trim() && !f.description?.trim() && !f.children?.length;
export const filledFields = (rows: Field[]): Field[] =>
  rows.filter((f) => !blankField(f));
// Saved configs only hold filled rows, so pad them back up for display.
export const padFields = (rows: Field[]): Field[] => [
  ...rows,
  ...Array.from({ length: Math.max(0, DEFAULT_FIELD_ROWS - rows.length) }, emptyField),
];
const complex = (type: Field['type']) => type === 'object' || type === 'array';

// WeakMap preserves stable React keys across field edits without polluting
// serialized JSON schemas sent to the backend or shown in batch JSON edit.
const fieldKeys = new WeakMap<Field, string>();
let nextFieldKeyId = 1;

function getFieldKey(field: Field): string {
  let key = fieldKeys.get(field);
  if (!key) {
    key = `field-${nextFieldKeyId++}`;
    fieldKeys.set(field, key);
  }
  return key;
}

function withPreservedKey(prev: Field, next: Field): Field {
  fieldKeys.set(next, getFieldKey(prev));
  return next;
}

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
  'grid grid-cols-[minmax(96px,1fr)_104px_minmax(110px,1.5fr)_40px_28px] items-center gap-2';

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
        nested
          ? 'ml-4 border-l border-border-button bg-bg-base/40 pl-3'
          : 'min-w-[460px] bg-[var(--surface)]'
      }
    >
      {!nested && (
        <div
          className={
            grid +
            ' border-b border-border-button bg-bg-card px-3 py-2 text-xs font-medium text-text-secondary'
          }
        >
          <span>字段名称</span>
          <span>字段类型</span>
          <span>字段说明</span>
          <span className="text-center">必填</span>
          <span />
        </div>
      )}
      {rows.map((f, i) => {
        const patch = (diff: Partial<Field>) =>
          change(
            rows.map((r, j) =>
              i === j ? withPreservedKey(r, { ...r, ...diff }) : r,
            ),
          );
        const handleRequiredChange = (checked: CheckedState) => {
          patch({ required: checked === true });
        };
        const handleTypeChange = (value: string) => {
          const type = value as Field['type'];
          patch({
            type,
            children: complex(type)
              ? (f.children ?? [emptyField()])
              : undefined,
          });
        };
        return (
          <div
            key={getFieldKey(f)}
            className="border-b border-border-button last:border-b-0"
          >
            <div className={grid + ' px-3 py-2'}>
              <input
                className={control}
                aria-label="字段名称"
                placeholder="字段名"
                value={f.name}
                onChange={(e) => patch({ name: e.target.value })}
              />
              <Select value={f.type} onValueChange={handleTypeChange}>
                <SelectTrigger
                  aria-label="字段类型"
                  className="h-8 bg-[var(--surface)] px-2 text-xs"
                >
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  {Object.entries(types).map(([k, v]) =>
                    nested && complex(k as Field['type']) ? null : (
                      <SelectItem key={k} value={k} className="text-xs">
                        {v}
                      </SelectItem>
                    ),
                  )}
                </SelectContent>
              </Select>
              <input
                className={control}
                aria-label="字段说明"
                placeholder="填写含义或格式要求"
                value={f.description ?? ''}
                onChange={(e) => patch({ description: e.target.value })}
              />
              <div className="flex justify-center">
                <Checkbox
                  aria-label="必填"
                  checked={!!f.required}
                  onCheckedChange={handleRequiredChange}
                />
              </div>
              <Button
                size="icon-xs"
                variant="ghost"
                aria-label="移除字段"
                className="text-text-secondary hover:text-state-error"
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
      <div className="border-t border-border-button/60 px-2 py-1.5">
        <Button
          size="xs"
          variant="ghost"
          className="h-7 gap-1 px-2 text-xs text-text-secondary hover:text-text-primary"
          disabled={rows.length >= 100}
          onClick={() => change([...rows, emptyField()])}
        >
          <Plus size={14} />
          {nested ? '添加子字段' : '添加字段'}
        </Button>
      </div>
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
