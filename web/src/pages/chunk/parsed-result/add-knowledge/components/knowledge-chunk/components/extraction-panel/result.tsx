import { Button } from '@/components/ui/button';
import message from '@/components/ui/message';
import type { IParsedMarkdownBlock } from '@/interfaces/database/dataset';
import { cn } from '@/lib/utils';
import { Copy, Download, Pencil, LocateFixed } from 'lucide-react';
import { useState } from 'react';
import { bar } from './fields';

export type Value = {
  name: string;
  value: unknown;
  source?: IParsedMarkdownBlock;
  explanation?: string;
  edited?: boolean;
};
export type Result = { model: string; fields: Value[] };
export const json = (v: unknown) => JSON.stringify(v, null, 2);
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
function display(value: unknown) {
  if (value == null) return <span className="text-amber-600">未提取</span>;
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
                  className="border border-border-button p-2 whitespace-nowrap"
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
  status,
  id,
  select,
  edit,
  locked,
}: {
  data: Result;
  id: string;
  status: string;
  select: (v: Value) => void;
  edit: (v: Value) => void;
  locked: boolean;
}) {
  const [hide, setHide] = useState(false);
  const [view, setView] = useState('字段详情');
  const [active, setActive] = useState('');
  const output =
    view === '字段与证据'
      ? { document_id: id, status, ...data }
      : Object.fromEntries(data.fields.map((v) => [v.name, v.value]));
  const rows = data.fields.filter((v) => !hide || v.value != null);
  return (
    <>
      <div className={bar}>
        {['字段详情', 'JSON', '字段与证据'].map((v) => (
          <Button
            key={v}
            size="sm"
            variant={view === v ? 'outline' : 'ghost'}
            onClick={() => setView(v)}
          >
            {v}
          </Button>
        ))}
        <div className="ml-auto flex items-center gap-2">
          {view === '字段详情' && (
            <label className="flex items-center gap-1 text-xs">
              <input
                type="checkbox"
                checked={hide}
                onChange={(e) => setHide(e.target.checked)}
              />
              隐藏空值
            </label>
          )}
          <Button
            variant="ghost"
            size="xs"
            aria-label="复制 JSON"
            onClick={() => copy(json(output))}
          >
            <Copy size={15} />
          </Button>
          <Button
            variant="ghost"
            size="xs"
            aria-label="下载 JSON"
            onClick={() => download(output, id + '-extraction')}
          >
            <Download size={15} />
          </Button>
        </div>
      </div>
      <div className="min-h-0 flex-1 overflow-auto p-4">
        {view !== '字段详情' ? (
          <pre className="rounded-lg bg-bg-card p-4 text-xs leading-6 whitespace-pre-wrap wrap-anywhere select-text">
            {json(output)}
          </pre>
        ) : (
          <>
            <div className="mb-3 flex items-center gap-2">
              <strong>抽取字段</strong>
              <span className="text-xs text-text-secondary">{rows.length}</span>
              <span className="ml-auto truncate text-xs text-text-secondary">
                {data.model}
              </span>
            </div>
            <div className="overflow-hidden rounded-lg border border-border-button">
              {rows.length === 0 && (
                <div className="p-6 text-center text-text-secondary">
                  没有非空字段
                </div>
              )}
              {rows.map((v) => (
                <div
                  key={v.name}
                  className={cn(
                    'flex items-stretch border-b border-border-button last:border-0 hover:bg-bg-card',
                    active === v.name &&
                      'bg-[color-mix(in_srgb,var(--dashboard-blue)_10%,transparent)] text-[var(--dashboard-blue)]',
                  )}
                >
                  <div
                    role="button"
                    tabIndex={0}
                    className="flex min-w-0 flex-1 cursor-pointer items-stretch text-left wrap-anywhere"
                    onKeyDown={(e) => {
                      if (e.key === 'Enter') e.currentTarget.click();
                    }}
                    onClick={() => {
                      setActive(v.name);
                      select(v);
                    }}
                  >
                    <span className="w-1/4 shrink-0 bg-bg-card p-3 text-text-secondary">
                      {v.name}
                    </span>
                    <div className="min-w-0 flex-1 p-3 whitespace-pre-wrap">
                      {display(v.value)}
                      {v.edited && (
                        <small className="ml-2 text-text-secondary">
                          已修订
                        </small>
                      )}
                      {v.explanation && (
                        <p className="mt-1 text-xs text-text-secondary">
                          {v.explanation}
                        </p>
                      )}
                      {active === v.name && v.source && (
                        <p className="mt-2 border-l-2 border-current pl-2 text-xs leading-5">
                          {v.source.markdown}
                        </p>
                      )}
                    </div>
                    {v.source && (
                      <span className="flex shrink-0 items-center gap-1 px-1 text-xs text-[var(--dashboard-blue)]">
                        <LocateFixed size={13} />
                        {v.source.page ? '第 ' + v.source.page + ' 页' : '原文'}
                      </span>
                    )}
                  </div>
                  {!locked && (
                    <Button
                      className="m-2 self-center"
                      size="xs"
                      variant="ghost"
                      aria-label={'编辑' + v.name}
                      onClick={() => edit(v)}
                    >
                      <Pencil size={14} />
                    </Button>
                  )}
                </div>
              ))}
            </div>
          </>
        )}
      </div>
    </>
  );
}
