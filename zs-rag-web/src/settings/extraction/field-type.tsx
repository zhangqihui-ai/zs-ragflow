import { ChevronDown } from 'lucide-react';
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuPortal,
  DropdownMenuSub,
  DropdownMenuSubContent,
  DropdownMenuSubTrigger,
  DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu';

const Labels = {
  string: '文本',
  number: '数字',
  integer: '整数',
  date: '日期',
  boolean: '布尔',
  object: '对象',
};
type ItemType = keyof typeof Labels;
const Options = Object.keys(Labels) as ItemType[];
export type Field = {
  name: string;
  type: ItemType | 'array';
  item_type?: ItemType;
  description?: string;
  required?: boolean;
  children?: Field[];
};

export const emptyField = (): Field => ({ name: '', type: 'string' });

function elementType(field: Field) {
  return field.type === 'array' ? (field.item_type ?? 'object') : field.type;
}

export function validFields(rows: Field[], nested = false): boolean {
  if (!Array.isArray(rows) || !rows.length || rows.length > 100) return false;
  const names = new Set<string>();
  for (const field of rows) {
    if (
      !field ||
      typeof field.name !== 'string' ||
      !field.name ||
      field.name.trim() !== field.name ||
      names.has(field.name)
    )
      return false;
    names.add(field.name);
    if (
      field.description !== undefined &&
      typeof field.description !== 'string'
    )
      return false;
    if (field.required !== undefined && typeof field.required !== 'boolean')
      return false;
    if (field.type !== 'array' && field.item_type !== undefined) return false;
    if (nested && field.type === 'array') return false;
    const type = elementType(field);
    if (!Options.includes(type)) return false;
    if (type === 'object') {
      if (nested || !validFields(field.children ?? [], true)) return false;
    } else if (field.children !== undefined) return false;
  }
  return true;
}

export function matchesField(field: Field, value: unknown): boolean {
  if (value == null) return !field.required;
  if (field.type === 'array') {
    const item = { ...field, type: elementType(field), required: true };
    return (
      Array.isArray(value) &&
      (!field.required || value.length > 0) &&
      value.every((entry) => matchesField(item, entry))
    );
  }
  if (field.type === 'object') {
    if (typeof value !== 'object' || Array.isArray(value)) return false;
    const record = value as Record<string, unknown>;
    return !!field.children?.every((child) =>
      matchesField(
        child,
        Object.hasOwn(record, child.name) ? record[child.name] : null,
      ),
    );
  }
  if (field.type === 'integer') return Number.isSafeInteger(value);
  if (field.type === 'number') return Number.isFinite(value);
  return typeof value === (field.type === 'date' ? 'string' : field.type);
}

type PickerProps = {
  field: Field;
  nested: boolean;
  patch: (diff: Partial<Field>) => void;
};

export function FieldTypePicker({ field, nested, patch }: PickerProps) {
  const array = field.type === 'array';
  const type = elementType(field);
  const label = array ? '[' + Labels[type] + ']' : Labels[type];
  function option(item: ItemType, asArray: boolean) {
    function choose() {
      patch({
        type: asArray ? 'array' : item,
        item_type: asArray ? item : undefined,
        children:
          item === 'object' ? (field.children ?? [emptyField()]) : undefined,
      });
    }
    return (
      <DropdownMenuItem
        key={item}
        onSelect={choose}
        className="ex-type-option"
        data-selected={array === asArray && type === item}
      >
        {Labels[item]}
      </DropdownMenuItem>
    );
  }
  return (
    <DropdownMenu>
      <DropdownMenuTrigger
        className="ex-type-trigger"
        aria-label="字段类型"
        title={label}
      >
        <span>{label}</span>
        <ChevronDown size={13} />
      </DropdownMenuTrigger>
      <DropdownMenuContent align="start" className="ex-type-menu">
        {Options.filter((item) => !nested || item !== 'object').map((item) =>
          option(item, false),
        )}
        {!nested && (
          <DropdownMenuSub>
            <DropdownMenuSubTrigger
              className="ex-type-option"
              data-selected={array}
            >
              数组
            </DropdownMenuSubTrigger>
            <DropdownMenuPortal>
              <DropdownMenuSubContent className="ex-type-menu">
                {Options.map((item) => option(item, true))}
              </DropdownMenuSubContent>
            </DropdownMenuPortal>
          </DropdownMenuSub>
        )}
      </DropdownMenuContent>
    </DropdownMenu>
  );
}
