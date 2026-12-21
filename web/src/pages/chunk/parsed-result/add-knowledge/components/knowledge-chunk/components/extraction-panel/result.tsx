import { Button } from '@/components/ui/button';
import { Checkbox } from '@/components/ui/checkbox';
import message from '@/components/ui/message';
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select';
import type { IParsedMarkdownBlock } from '@/interfaces/database/dataset';
import { cn } from '@/lib/utils';
import {
  Check,
  Copy,
  Download,
  FileSpreadsheet,
  LocateFixed,
  Pencil,
  X,
} from 'lucide-react';
import { useCallback, useEffect, useRef, useState } from 'react';
import { bar, control, type Field } from './fields';

export type Value = {
  name: string;
  value: unknown;
  quote?: string;
  source?: IParsedMarkdownBlock;
  explanation?: string;
  edited?: boolean;
};
export type Result = { model: string; fields: Value[] };
export const json = (v: unknown) => JSON.stringify(v, null, 2);

const EMPTY_BOOL_VALUE = '__empty__';

export function download(data: unknown, name: string) {
  const a = document.createElement('a');
  a.href = URL.createObjectURL(
    new Blob([json(data)], { type: 'application/json' }),
  );
  a.download = name + '.json';
  a.click();
  setTimeout(() => URL.revokeObjectURL(a.href), 1000);
}

export function copy(text: string) {
  navigator.clipboard
    .writeText(text)
    .then(() => message.success('已复制'))
    .catch(() => message.error('复制失败'));
}

function cellText(value: unknown) {
  if (value == null) return '';
  return typeof value === 'object' ? JSON.stringify(value) : String(value);
}

function safeSheetName(raw: string, used: Set<string>) {
  const base =
    raw
      .replace(/[\\/?*[\]:]/g, '_')
      .trim()
      .slice(0, 28) || '明细';
  let name = base;
  let n = 2;
  while (used.has(name)) {
    name = `${base.slice(0, 25)}_${n++}`;
  }
  used.add(name);
  return name;
}

async function exportSingleExcel(data: Result, baseName: string) {
  try {
    const XLSX = await import('xlsx');
    const book = XLSX.utils.book_new();
    const usedNames = new Set<string>(['抽取结果']);
    const summaryRows: unknown[][] = [
      ['字段名称', '抽取结果', '原文摘录', '页码', '抽取说明', '人工修订'],
    ];
    for (const field of data.fields) {
      summaryRows.push([
        field.name,
        typeof field.value === 'number' || typeof field.value === 'boolean'
          ? field.value
          : cellText(field.value),
        field.quote ?? '',
        field.source?.page ? `第 ${field.source.page} 页` : '',
        field.explanation ?? '',
        field.edited ? '是' : '',
      ]);
    }
    const summarySheet = XLSX.utils.aoa_to_sheet(summaryRows);
    summarySheet['!cols'] = [
      { wch: 22 },
      { wch: 42 },
      { wch: 36 },
      { wch: 10 },
      { wch: 30 },
      { wch: 10 },
    ];
    XLSX.utils.book_append_sheet(book, summarySheet, '抽取结果');

    // Append each array-of-objects field as its own clean worksheet.
    for (const field of data.fields) {
      if (
        Array.isArray(field.value) &&
        field.value.length > 0 &&
        field.value.every(
          (row) => row && typeof row === 'object' && !Array.isArray(row),
        )
      ) {
        const rows = field.value as Array<Record<string, unknown>>;
        const keys = Array.from(
          new Set(rows.flatMap((row) => Object.keys(row))),
        );
        const sheetRows: unknown[][] = [
          keys,
          ...rows.map((row) =>
            keys.map((k) => {
              const v = Object.hasOwn(row, k) ? row[k] : '';
              return typeof v === 'number' || typeof v === 'boolean'
                ? v
                : cellText(v);
            }),
          ),
        ];
        const subSheet = XLSX.utils.aoa_to_sheet(sheetRows);
        subSheet['!cols'] = keys.map(() => ({ wch: 24 }));
        XLSX.utils.book_append_sheet(
          book,
          subSheet,
          safeSheetName(field.name, usedNames),
        );
      }
    }

    const cleanName = (baseName || 'extraction')
      .replace(/\.[^.]+$/, '')
      .replace(/[\\/:*?"<>|]/g, '_');
    XLSX.writeFile(book, `${cleanName}-抽取结果.xlsx`);
  } catch {
    message.error('Excel 导出失败，请下载 JSON 查看完整结果');
  }
}

function isScalarField(v: Value, field?: Field) {
  if (field) return field.type !== 'object' && field.type !== 'array';
  return v.value == null || typeof v.value !== 'object';
}

function parseScalarDraft(
  draft: string,
  v: Value,
  field?: Field,
): { ok: true; value: unknown } | { ok: false; message: string } {
  const trimmed = draft.trim();
  if (!trimmed || trimmed === EMPTY_BOOL_VALUE) {
    return { ok: true, value: null };
  }
  const targetType = field?.type ?? typeof v.value;
  if (targetType === 'number') {
    const cleaned = trimmed.replace(/,/g, '');
    const parsed = Number(cleaned);
    if (!Number.isFinite(parsed)) {
      return { ok: false, message: '请输入有效的数字' };
    }
    return { ok: true, value: parsed };
  }
  if (targetType === 'boolean') {
    if (trimmed === 'true') return { ok: true, value: true };
    if (trimmed === 'false') return { ok: true, value: false };
    return { ok: false, message: '请选择是或否' };
  }
  return { ok: true, value: draft };
}

function display(value: unknown) {
  if (value == null) return <span className="text-state-warning">未提取</span>;
  if (typeof value === 'boolean') return value ? '是 (true)' : '否 (false)';
  if (
    Array.isArray(value) &&
    value.length &&
    value.every((v) => v && typeof v === 'object' && !Array.isArray(v))
  ) {
    const keys = Array.from(new Set(value.flatMap((v) => Object.keys(v))));
    return (
      <div className="overflow-auto">
        <table className="w-full text-xs">
          <thead>
            <tr>
              {keys.map((k) => (
                <th
                  className="border border-border-button bg-bg-card p-2 whitespace-nowrap"
                  key={k}
                >
                  {k}
                </th>
              ))}
            </tr>
          </thead>
          <tbody>
            {value.map((row, i) => (
              <tr key={i}>
                {keys.map((k) => (
                  <td
                    key={k}
                    className="min-w-20 border border-border-button p-2"
                  >
                    {Object.hasOwn(row, k)
                      ? json(row[k])?.replace(/^"|"$/g, '')
                      : '—'}
                  </td>
                ))}
              </tr>
            ))}
          </tbody>
        </table>
      </div>
    );
  }
  return typeof value === 'string' ? value : json(value);
}

export function Results({
  data,
  schema,
  docName,
  status,
  id,
  activeName,
  scrollTarget,
  select,
  onInlineSave,
  editComplex,
  locked,
}: {
  data: Result;
  schema: Field[];
  docName?: string;
  id: string;
  status: string;
  activeName: string;
  scrollTarget?: { name: string; seq: number };
  select: (v: Value, index: number) => void;
  onInlineSave: (v: Value, nextValue: unknown) => void;
  editComplex: (v: Value) => void;
  locked: boolean;
}) {
  const [hide, setHide] = useState(false);
  const [view, setView] = useState('字段详情');
  const [inlineEditing, setInlineEditing] = useState<string | null>(null);
  const [draft, setDraft] = useState('');
  const rowRefs = useRef(new Map<string, HTMLDivElement>());

  const registerRowRef = useCallback(
    (name: string, el: HTMLDivElement | null) => {
      if (el) rowRefs.current.set(name, el);
      else rowRefs.current.delete(name);
    },
    [],
  );

  useEffect(() => {
    if (!scrollTarget || view !== '字段详情') return;
    const node = rowRefs.current.get(scrollTarget.name);
    if (node) {
      node.scrollIntoView({ behavior: 'smooth', block: 'center' });
    }
  }, [scrollTarget, view]);

  useEffect(() => {
    if (locked) setInlineEditing(null);
  }, [locked]);

  const output =
    view === '字段与证据'
      ? { document_id: id, status, ...data }
      : Object.fromEntries(data.fields.map((v) => [v.name, v.value]));
  const indexedRows = data.fields
    .map((v, fieldIndex) => ({ v, fieldIndex }))
    .filter(({ v }) => !hide || v.value != null);

  function startInlineEdit(v: Value) {
    setInlineEditing(v.name);
    if (v.value == null) {
      setDraft('');
    } else if (typeof v.value === 'boolean') {
      setDraft(v.value ? 'true' : 'false');
    } else {
      setDraft(String(v.value));
    }
  }

  function commitInlineEdit(v: Value, field?: Field) {
    const parsed = parseScalarDraft(draft, v, field);
    if (!parsed.ok) {
      message.error(parsed.message);
      return;
    }
    setInlineEditing(null);
    if (parsed.value !== v.value) {
      onInlineSave(v, parsed.value);
    }
  }

  return (
    <>
      <div className={bar}>
        <div className="inline-flex items-center gap-0.5 rounded-md bg-bg-card p-0.5">
          {['字段详情', 'JSON', '字段与证据'].map((v) => (
            <button
              key={v}
              type="button"
              onClick={() => setView(v)}
              className={cn(
                'h-7 rounded px-2.5 text-xs transition-colors',
                view === v
                  ? 'bg-[var(--surface)] font-medium text-text-primary shadow-xs'
                  : 'text-text-secondary hover:text-text-primary',
              )}
            >
              {v}
            </button>
          ))}
        </div>
        <div className="ml-auto flex items-center gap-1.5">
          {view === '字段详情' && (
            <label className="mr-1 flex cursor-pointer items-center gap-1.5 text-xs text-text-secondary">
              <Checkbox
                checked={hide}
                onCheckedChange={(checked) => setHide(checked === true)}
              />
              隐藏空值
            </label>
          )}
          <Button
            variant="ghost"
            size="icon-xs"
            title="复制 JSON"
            aria-label="复制 JSON"
            onClick={() => copy(json(output))}
          >
            <Copy size={14} />
          </Button>
          <Button
            variant="ghost"
            size="icon-xs"
            title="下载 JSON"
            aria-label="下载 JSON"
            onClick={() => download(output, (docName || id) + '-extraction')}
          >
            <Download size={14} />
          </Button>
          <Button
            variant="outline"
            size="xs"
            className="h-7 gap-1 px-2 text-xs"
            title="导出 Excel"
            aria-label="导出 Excel"
            onClick={() => void exportSingleExcel(data, docName || id)}
          >
            <FileSpreadsheet size={14} />
            导出 Excel
          </Button>
        </div>
      </div>
      <div className="min-h-0 flex-1 overflow-auto p-3.5">
        {view !== '字段详情' ? (
          <pre className="rounded-lg border border-border-button bg-[var(--surface)] p-4 font-mono text-xs leading-6 whitespace-pre-wrap wrap-anywhere select-text">
            {json(output)}
          </pre>
        ) : (
          <>
            <div className="mb-2.5 flex items-center gap-2">
              <strong className="text-xs font-semibold">抽取字段</strong>
              <span className="text-xs text-text-secondary">
                {indexedRows.length}
              </span>
              <span className="text-xs text-text-secondary">
                {locked
                  ? '· 已锁定，点底部「重新校对」可原地编辑'
                  : '· 点击字段值可直接原地修改'}
              </span>
              <span className="ml-auto truncate text-xs text-text-secondary">
                {data.model}
              </span>
            </div>
            <div className="overflow-hidden rounded-lg border border-border-button bg-[var(--surface)]">
              {indexedRows.length === 0 && (
                <div className="p-6 text-center text-xs text-text-secondary">
                  没有非空字段
                </div>
              )}
              {indexedRows.map(({ v, fieldIndex }) => {
                const field = schema.find((f) => f.name === v.name);
                const scalar = isScalarField(v, field);
                const isEditingHere = !locked && inlineEditing === v.name;
                const isBool =
                  field?.type === 'boolean' || typeof v.value === 'boolean';
                const isMultiline =
                  typeof v.value === 'string' &&
                  (v.value.includes('\n') || v.value.length > 60);
                return (
                  <div
                    key={v.name}
                    ref={(el) => registerRowRef(v.name, el)}
                    className={cn(
                      'scroll-mt-4 flex items-stretch border-b border-border-button last:border-0 transition-colors hover:bg-bg-card/50',
                      activeName === v.name &&
                        'bg-[color-mix(in_srgb,var(--dashboard-blue)_8%,transparent)]',
                    )}
                  >
                    <div
                      role="button"
                      tabIndex={0}
                      className="flex min-w-0 flex-1 cursor-pointer items-stretch text-left wrap-anywhere"
                      onKeyDown={(e) => {
                        if (e.key === 'Enter' && e.target === e.currentTarget) {
                          select(v, fieldIndex);
                        }
                      }}
                      onClick={() => select(v, fieldIndex)}
                    >
                      <span
                        className={cn(
                          'w-1/4 shrink-0 border-r border-border-button/60 bg-bg-base/70 px-3 py-2.5 text-xs text-text-secondary',
                          activeName === v.name &&
                            'border-l-2 border-l-[var(--dashboard-blue)] font-medium text-[var(--dashboard-blue)]',
                        )}
                      >
                        {v.name}
                      </span>
                      <div className="min-w-0 flex-1 px-3 py-2.5 text-[13px] leading-relaxed whitespace-pre-wrap">
                        {isEditingHere ? (
                          <div
                            className="flex items-start gap-1.5"
                            onClick={(e) => e.stopPropagation()}
                          >
                            {isBool ? (
                              <Select
                                value={draft || EMPTY_BOOL_VALUE}
                                onValueChange={(val) =>
                                  setDraft(val === EMPTY_BOOL_VALUE ? '' : val)
                                }
                              >
                                <SelectTrigger className="h-8 w-36 bg-[var(--surface)] px-2 text-xs">
                                  <SelectValue />
                                </SelectTrigger>
                                <SelectContent>
                                  <SelectItem
                                    value={EMPTY_BOOL_VALUE}
                                    className="text-xs"
                                  >
                                    未提取（空）
                                  </SelectItem>
                                  <SelectItem value="true" className="text-xs">
                                    是 (true)
                                  </SelectItem>
                                  <SelectItem value="false" className="text-xs">
                                    否 (false)
                                  </SelectItem>
                                </SelectContent>
                              </Select>
                            ) : isMultiline ? (
                              <textarea
                                autoFocus
                                rows={3}
                                className={
                                  control + ' h-auto min-h-16 flex-1 py-1.5'
                                }
                                value={draft}
                                onChange={(e) => setDraft(e.target.value)}
                                onKeyDown={(e) => {
                                  if (
                                    e.key === 'Enter' &&
                                    (e.metaKey || e.ctrlKey)
                                  ) {
                                    commitInlineEdit(v, field);
                                  } else if (e.key === 'Escape') {
                                    setInlineEditing(null);
                                  }
                                }}
                              />
                            ) : (
                              <input
                                autoFocus
                                className={control + ' flex-1'}
                                placeholder="留空表示未提取"
                                value={draft}
                                onChange={(e) => setDraft(e.target.value)}
                                onKeyDown={(e) => {
                                  if (e.key === 'Enter') {
                                    commitInlineEdit(v, field);
                                  } else if (e.key === 'Escape') {
                                    setInlineEditing(null);
                                  }
                                }}
                              />
                            )}
                            <Button
                              size="icon-xs"
                              className="bg-[var(--creation-primary)] text-[var(--creation-on-primary)] hover:opacity-90"
                              title="保存"
                              aria-label="保存修改"
                              onClick={() => commitInlineEdit(v, field)}
                            >
                              <Check size={13} />
                            </Button>
                            <Button
                              size="icon-xs"
                              variant="ghost"
                              title="取消"
                              aria-label="取消修改"
                              onClick={() => setInlineEditing(null)}
                            >
                              <X size={13} />
                            </Button>
                          </div>
                        ) : (
                          <div
                            className={cn(
                              !locked &&
                                scalar &&
                                '-mx-1 rounded px-1 hover:bg-bg-card',
                            )}
                            onClick={(e) => {
                              select(v, fieldIndex);
                              if (!locked && scalar) {
                                e.stopPropagation();
                                startInlineEdit(v);
                              }
                            }}
                          >
                            {display(v.value)}
                            {v.edited && (
                              <small className="ml-2 text-text-secondary">
                                已修订
                              </small>
                            )}
                          </div>
                        )}
                        {v.explanation && (
                          <p className="mt-1 text-xs text-text-secondary">
                            {v.explanation}
                          </p>
                        )}
                        {activeName === v.name && (v.quote || v.source) && (
                          <p className="mt-2 border-l-2 border-[var(--dashboard-blue)] pl-2 text-xs leading-5 text-text-secondary">
                            {v.quote || v.source?.markdown}
                          </p>
                        )}
                      </div>
                      {v.source && (
                        <span className="flex shrink-0 items-center gap-1 px-2 text-xs text-[var(--dashboard-blue)]">
                          <LocateFixed size={13} />
                          {v.source.page
                            ? '第 ' + v.source.page + ' 页'
                            : '原文'}
                        </span>
                      )}
                    </div>
                    {!locked && !isEditingHere && (
                      <Button
                        className="m-2 self-center text-text-secondary hover:text-text-primary"
                        size="icon-xs"
                        variant="ghost"
                        aria-label={'编辑' + v.name}
                        onClick={() => {
                          if (scalar) startInlineEdit(v);
                          else editComplex(v);
                        }}
                      >
                        <Pencil size={13} />
                      </Button>
                    )}
                  </div>
                );
              })}
            </div>
          </>
        )}
      </div>
    </>
  );
}
