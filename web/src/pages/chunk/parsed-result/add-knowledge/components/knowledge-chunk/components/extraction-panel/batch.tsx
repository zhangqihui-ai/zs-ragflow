import { Button } from '@/components/ui/button';
import { Checkbox } from '@/components/ui/checkbox';
import { SearchInput } from '@/components/ui/input';
import message from '@/components/ui/message';
import { cn } from '@/lib/utils';
import {
  cancelExtractionBatch,
  createExtractionBatch,
  getExtractionBatch,
  listDocument,
  listExtractionBatches,
} from '@/services/knowledge-service';
import { useEffect, useState } from 'react';
import { download, type Result } from './result';

type Doc = {
  id: string;
  name: string;
  chunk_count?: number;
  chunk_num?: number;
  ingestion_status?: string;
};
type Summary = {
  id: string;
  created_at: string;
  total: number;
  done: number;
  failed: number;
};
const labels = {
  queued: '等待中',
  cancelled: '已取消',
  running: '抽取中',
  done: '已完成',
  failed: '失败',
};
type Item = {
  doc_id: string;
  name: string;
  status: keyof typeof labels;
  result?: Result;
  error?: string;
};
type Detail = {
  id: string;
  items: Item[];
  config: { fields?: { name: string }[] };
};

const primaryBtnClass =
  'h-8 px-3 text-xs bg-[var(--creation-primary)] text-[var(--creation-on-primary)] hover:opacity-90';

function isDocParsed(doc: Doc) {
  const count = doc.chunk_count ?? doc.chunk_num ?? 0;
  return count > 0;
}

function cell(value: unknown) {
  if (value == null) return '';
  return typeof value === 'object' ? JSON.stringify(value) : String(value);
}

function matrix(detail: Detail) {
  const names = new Set(detail.config.fields?.map((f) => f.name));
  const data = detail.items.map((item) => {
    const fields = new Map<string, unknown>();
    for (const f of item.result?.fields ?? []) {
      names.add(f.name);
      fields.set(f.name, f.value);
    }
    return fields;
  });
  return [
    ['文档名称', '状态', '失败原因', ...names],
    ...detail.items.map((item, i) => [
      item.name,
      labels[item.status],
      item.error ?? '',
      ...Array.from(names, (n) => data[i].get(n) ?? ''),
    ]),
  ];
}

async function excel(rows: unknown[][], id: string) {
  try {
    const XLSX = await import('xlsx');
    const book = XLSX.utils.book_new();
    const sheet = XLSX.utils.aoa_to_sheet(
      rows.map((row) =>
        row.map((v) =>
          typeof v === 'number' || typeof v === 'boolean' ? v : cell(v),
        ),
      ),
    );
    sheet['!cols'] = rows[0].map((_, i) => ({
      wch: i === 0 ? 42 : i === 1 ? 12 : 26,
    }));
    XLSX.utils.book_append_sheet(book, sheet, '批量抽取');
    XLSX.writeFile(book, '批量抽取-' + id.slice(0, 8) + '.xlsx');
  } catch {
    message.error('Excel 导出失败，请下载 JSON 查看完整结果');
  }
}

function SummaryTable({
  detail,
  reload,
}: {
  detail: Detail;
  reload: () => void;
}) {
  const rows = matrix(detail);
  const done = detail.items.filter(
    (i) => i.status !== 'queued' && i.status !== 'running',
  ).length;
  return (
    <>
      <div className="flex flex-wrap items-center gap-2 text-xs">
        <span className="font-medium">
          已处理 {done} / {detail.items.length}
        </span>
        <span className="mr-auto text-text-secondary">
          {done === detail.items.length ? '处理结束' : '关闭页面后仍会继续抽取'}
        </span>
        {detail.items.some((i) => i.status === 'queued') && (
          <Button
            size="xs"
            variant="outline"
            className="h-8 px-2.5 text-xs"
            onClick={async () => {
              try {
                const { data } = await cancelExtractionBatch(detail.id);
                if (data.code === 0) reload();
              } catch {
                message.error('取消失败');
              }
            }}
          >
            取消排队文档
          </Button>
        )}
        <Button
          size="xs"
          variant="outline"
          className="h-8 px-2.5 text-xs"
          onClick={() => download(detail, '批量抽取-' + detail.id)}
        >
          下载 JSON
        </Button>
        <Button
          size="xs"
          className={primaryBtnClass}
          onClick={() => void excel(rows, detail.id)}
        >
          导出 Excel
        </Button>
      </div>
      <div className="max-h-[48vh] overflow-auto rounded-lg border border-border-button bg-[var(--surface)]">
        <table className="w-full text-left text-xs">
          <thead className="sticky top-0 bg-bg-card">
            <tr>
              {rows[0].map((h, i) => (
                <th
                  key={i}
                  className="px-3 py-2 font-medium text-text-secondary whitespace-nowrap"
                >
                  {cell(h)}
                </th>
              ))}
            </tr>
          </thead>
          <tbody>
            {rows.slice(1).map((row, i) => (
              <tr key={i} className="border-t border-border-button">
                {row.map((v, j) => (
                  <td key={j} className="px-3 py-2 align-top">
                    <div className="max-h-36 min-w-20 max-w-64 overflow-auto wrap-anywhere">
                      {cell(v) || '—'}
                    </div>
                  </td>
                ))}
              </tr>
            ))}
          </tbody>
        </table>
      </div>
    </>
  );
}

export function BatchPanel({
  kb,
  config,
  valid,
}: {
  kb: string;
  config: object;
  valid: boolean;
}) {
  const [view, setView] = useState<'new' | 'history' | 'detail'>('new');
  const [selected, choose] = useState<string[]>([]);
  const [docs, setDocs] = useState<Doc[]>([]);
  const [page, setPage] = useState(1);
  const [total, count] = useState(0);
  const [searchInput, setSearchInput] = useState('');
  const [keywords, setKeywords] = useState('');
  const [history, setHistory] = useState<Summary[]>([]);
  const [id, setID] = useState('');
  const [detail, setDetail] = useState<Detail>();
  const [busy, setBusy] = useState(false);
  const [error, fail] = useState('');
  const [retry, refresh] = useState(0);

  useEffect(() => {
    const timer = setTimeout(() => {
      setKeywords(searchInput.trim());
      setPage(1);
    }, 250);
    return () => clearTimeout(timer);
  }, [searchInput]);

  function show(next: typeof view, batch = '') {
    setView(next);
    setID(batch);
    setDetail(undefined);
    setPage(1);
    fail('');
  }

  useEffect(() => {
    let active = true;
    let timer: ReturnType<typeof setTimeout>;
    async function fetchPage() {
      try {
        const { data } = await (view === 'new'
          ? listDocument({
              id: kb,
              page,
              page_size: 20,
              keywords: keywords || undefined,
            })
          : view === 'history'
            ? listExtractionBatches(kb, page)
            : getExtractionBatch(id));
        if (!active) return;
        if (data.code !== 0 || !data.data) throw new Error();
        let poll = false;
        if (view === 'new') {
          setDocs(data.data.docs ?? []);
          count(data.data.total ?? 0);
        } else if (view === 'history') {
          const rows: Summary[] = data.data;
          setHistory(rows);
          poll = rows.some((r) => r.done < r.total);
        } else {
          const current: Detail = data.data;
          setDetail(current);
          poll = current.items.some(
            (i) => i.status === 'queued' || i.status === 'running',
          );
        }
        if (poll) timer = setTimeout(fetchPage, 3000);
      } catch {
        if (active) fail('读取失败，请重试');
      }
    }
    fail('');
    void fetchPage();
    return () => {
      active = false;
      clearTimeout(timer);
    };
  }, [kb, page, keywords, id, view, retry]);

  async function submit() {
    setBusy(true);
    try {
      const { data } = await createExtractionBatch(kb, selected, config);
      if (data.code !== 0 || !data.data?.id) throw new Error();
      choose([]);
      show('detail', data.data.id);
    } catch {
      message.error('提交失败，请检查文档权限和抽取配置');
    } finally {
      setBusy(false);
    }
  }

  const parsedDocs = docs.filter(isDocParsed);
  const allParsedSelected =
    parsedDocs.length > 0 && parsedDocs.every((d) => selected.includes(d.id));

  return (
    <>
      <div className="flex flex-wrap items-center gap-2">
        <div className="inline-flex items-center gap-0.5 rounded-md bg-bg-card p-0.5">
          <button
            type="button"
            disabled={busy}
            onClick={() => show('new')}
            className={cn(
              'h-7 rounded px-2.5 text-xs transition-colors',
              view === 'new'
                ? 'bg-[var(--creation-primary)] font-medium text-[var(--creation-on-primary)] shadow-xs'
                : 'text-text-secondary hover:text-text-primary',
            )}
          >
            选择文档
          </button>
          <button
            type="button"
            disabled={busy}
            onClick={() => show('history')}
            className={cn(
              'h-7 rounded px-2.5 text-xs transition-colors',
              view === 'history' || view === 'detail'
                ? 'bg-[var(--creation-primary)] font-medium text-[var(--creation-on-primary)] shadow-xs'
                : 'text-text-secondary hover:text-text-primary',
            )}
          >
            历史记录
          </button>
        </div>
        {view !== 'detail' && (
          <>
            <span className="ml-auto" />
            <Button
              size="xs"
              variant="outline"
              className="h-7 px-2.5 text-xs"
              disabled={page <= 1}
              onClick={() => setPage(page - 1)}
            >
              上一页
            </Button>
            <span className="text-xs text-text-secondary">{page}</span>
            <Button
              size="xs"
              variant="outline"
              className="h-7 px-2.5 text-xs"
              disabled={
                view === 'new' ? page * 20 >= total : history.length < 20
              }
              onClick={() => setPage(page + 1)}
            >
              下一页
            </Button>
          </>
        )}
      </div>
      {error ? (
        <Button variant="outline" onClick={() => refresh(retry + 1)}>
          {error}
        </Button>
      ) : view === 'new' ? (
        <>
          <div className="flex flex-wrap items-center gap-3 text-xs">
            <span className="font-medium">已选 {selected.length} 份文档</span>
            <label className="flex cursor-pointer items-center gap-1.5 text-text-secondary">
              <Checkbox
                disabled={parsedDocs.length === 0}
                checked={allParsedSelected}
                onCheckedChange={(checked) =>
                  choose(
                    checked === true
                      ? [
                          ...new Set([
                            ...selected,
                            ...parsedDocs.map((d) => d.id),
                          ]),
                        ]
                      : selected.filter(
                          (docId) => !parsedDocs.some((d) => d.id === docId),
                        ),
                  )
                }
              />
              选择当前页已解析文档
            </label>
            <SearchInput
              rootClassName="ml-auto min-w-40 max-w-64 flex-1"
              className="h-8 text-xs"
              placeholder="搜索文档名称"
              value={searchInput}
              onChange={(e) => setSearchInput(e.target.value)}
            />
          </div>
          <div className="max-h-[42vh] overflow-auto rounded-lg border border-border-button bg-[var(--surface)]">
            {docs.length === 0 && (
              <p className="py-8 text-center text-xs text-text-secondary">
                {keywords ? '未找到匹配的文档' : '当前知识库暂无文档'}
              </p>
            )}
            {docs.map((d) => {
              const parsed = isDocParsed(d);
              return (
                <label
                  key={d.id}
                  className={cn(
                    'flex items-center gap-2.5 border-b border-border-button px-3 py-2 text-xs last:border-b-0',
                    parsed
                      ? 'cursor-pointer hover:bg-bg-card/50'
                      : 'cursor-not-allowed opacity-60',
                  )}
                >
                  <Checkbox
                    disabled={!parsed}
                    checked={selected.includes(d.id)}
                    onCheckedChange={(checked) =>
                      choose(
                        checked === true
                          ? [...selected, d.id]
                          : selected.filter((v) => v !== d.id),
                      )
                    }
                  />
                  <span className="min-w-0 flex-1 truncate" title={d.name}>
                    {d.name}
                  </span>
                  {!parsed && (
                    <span className="shrink-0 rounded bg-bg-card px-1.5 py-0.5 text-[11px] text-state-warning">
                      未解析
                    </span>
                  )}
                </label>
              );
            })}
          </div>
          <div className="flex flex-wrap items-center justify-between gap-2">
            <span className="text-xs text-text-secondary">
              {!valid
                ? '请先填写有效的抽取配置'
                : selected.length > 1000
                  ? '每批最多 1000 份文档'
                  : '仅可勾选已解析文档；提交后可在后台持续执行'}
            </span>
            <Button
              size="xs"
              className={primaryBtnClass}
              disabled={
                !valid || !selected.length || busy || selected.length > 1000
              }
              onClick={() => void submit()}
            >
              {busy ? '提交中…' : '开始批量抽取'}
            </Button>
          </div>
        </>
      ) : view === 'history' ? (
        <div className="max-h-[48vh] overflow-auto rounded-lg border border-border-button bg-[var(--surface)] text-xs">
          {history.length === 0 && (
            <p className="py-8 text-center text-text-secondary">
              暂无批量抽取记录
            </p>
          )}
          {history.map((row) => (
            <button
              className="flex w-full flex-wrap items-center gap-3 border-b border-border-button px-3 py-2.5 text-left last:border-b-0 hover:bg-bg-card/50"
              key={row.id}
              onClick={() => show('detail', row.id)}
            >
              <span>{new Date(row.created_at).toLocaleString()}</span>
              <span className="text-text-secondary">
                {row.done === row.total ? '处理结束' : '处理中'} {row.done}/
                {row.total}
              </span>
              {row.failed > 0 && (
                <span className="text-state-warning">{row.failed} 份失败</span>
              )}
              <span className="ml-auto text-[var(--dashboard-blue)]">
                查看汇总
              </span>
            </button>
          ))}
        </div>
      ) : detail ? (
        <SummaryTable reload={() => refresh(retry + 1)} detail={detail} />
      ) : (
        <p className="py-6 text-center text-xs text-text-secondary">
          正在读取抽取进度…
        </p>
      )}
    </>
  );
}
