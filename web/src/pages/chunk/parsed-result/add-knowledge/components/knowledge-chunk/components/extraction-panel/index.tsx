import { BatchPanel } from './batch';
import { Button } from '@/components/ui/button';
import { Dialog, DialogContent, DialogTitle } from '@/components/ui/dialog';
import message from '@/components/ui/message';
import { useGetKnowledgeSearchParams } from '@/hooks/route-hook';
import type { IParsedMarkdownBlock } from '@/interfaces/database/dataset';
import {
  extractDocument,
  listExtractionTemplates,
  saveExtractionTemplate,
  deleteExtractionTemplate,
} from '@/services/knowledge-service';
import api from '@/utils/api';
import { useFetchUserInfo } from '@/hooks/use-user-setting-request';
import {
  ClipboardList,
  Ellipsis,
  Play,
  Save,
  SlidersHorizontal,
  Zap,
} from 'lucide-react';
import { useEffect, useRef, useState } from 'react';
import { createPortal } from 'react-dom';
import {
  bar,
  control,
  emptyField,
  FieldList,
  validFields,
  matchesField,
  type Field,
} from './fields';
import {
  copy,
  download,
  json,
  Results,
  type Result,
  type Value,
} from './result';

type Config = {
  mode: 'prompt' | 'fields';
  fields: Field[];
  prompt: string;
  evidence: boolean;
  explain: boolean;
  from?: number;
  to?: number;
};
const initial: Config = {
  mode: 'fields',
  fields: [emptyField()],
  prompt: '',
  evidence: true,
  explain: false,
};
type Template = { id: string; name: string; config: Config };
function load(key: string): Record<string, Config> {
  try {
    return JSON.parse(localStorage.getItem(key) ?? '{}') ?? {};
  } catch {
    return {};
  }
}
export default function ExtractionPanel({
  id,
  visible,
  tools,
  onSource,
}: {
  id: string;
  visible: boolean;
  tools: HTMLElement | null;
  onSource: (b?: IParsedMarkdownBlock) => void;
}) {
  const { knowledgeId } = useGetKnowledgeSearchParams();
  const { data: user } = useFetchUserInfo();
  const key =
    user?.id && knowledgeId ? 'extraction:' + user.id + ':' + knowledgeId : '';
  const [template, setTemplate] = useState('');
  const [templates, setTemplates] = useState<Template[]>([]);
  const [saving, setSaving] = useState(false);
  const [local, setLocal] = useState<Record<string, Config>>({});
  useEffect(() => {
    if (!visible) return;
    let active = true;
    setLocal(key ? load(key) : {});
    listExtractionTemplates()
      .then(({ data }) => {
        if (active && data.code === 0) setTemplates(data.data);
      })
      .catch(() => {
        if (active) message.error('模板加载失败');
      });
    return () => {
      active = false;
    };
  }, [visible, key]);
  const current = templates.find((t) => t.id === template);
  const [schema, setSchema] = useState<Field[]>([]);
  const [cfg, set] = useState(initial);
  const [result, setResult] = useState<Result>();
  const [review, setReview] = useState('待校对');
  const [show, setShow] = useState(false);
  const [modal, open] = useState('');
  const [text, write] = useState('');
  const [editing, edit] = useState<Value>();
  const [busy, start] = useState('');
  const [error, fail] = useState('');
  const task = useRef<AbortController>();
  useEffect(() => () => task.current?.abort(), []);
  const fields = cfg.mode === 'fields';
  const body = {
    ...cfg,
    fields: fields ? cfg.fields : undefined,
    prompt: fields ? undefined : cfg.prompt,
  };
  const valid = fields ? validFields(cfg.fields) : !!cfg.prompt.trim();
  const apiCode =
    'fetch(' +
    JSON.stringify(api.documentExtract(id)) +
    ', {\n  method: "POST",\n  headers: { "Content-Type": "application/json", Authorization: "Bearer <TOKEN>" },\n  body: JSON.stringify(' +
    json(body) +
    ')\n}).then(r => r.json())';
  function dialog(title: string, value = '') {
    write(value);
    open(title);
  }
  function change(patch: Partial<Config>) {
    set({ ...cfg, ...patch });
    setTemplate('');
    fail('');
  }
  async function persist(name?: string) {
    setSaving(true);
    try {
      const { data } = name
        ? await saveExtractionTemplate(name, body)
        : await deleteExtractionTemplate(template);
      if (data.code !== 0) return;
      if (name) {
        setTemplates((prev) => [...prev, data.data]);
        setTemplate(data.data.id);
      } else {
        setTemplates((prev) => prev.filter((t) => t.id !== template));
        setTemplate('');
      }
      open('');
      message.success(name ? '模板已保存，可在其他知识库中选择' : '已删除模板');
    } catch {
      message.error('模板操作失败，请重试');
    } finally {
      setSaving(false);
    }
  }
  async function run(mode: 'one' | 'generate') {
    if (mode !== 'generate' && !valid) {
      message.error('请填写抽取要求或完整且不重复的字段名');
      return;
    }
    if (
      mode !== 'generate' &&
      ((cfg.from !== undefined &&
        (!Number.isInteger(cfg.from) || cfg.from < 1)) ||
        (cfg.to !== undefined &&
          (!Number.isInteger(cfg.to) || cfg.to < (cfg.from ?? 1))))
    ) {
      message.error('请检查页码范围');
      return;
    }
    const controller = new AbortController();
    task.current = controller;
    const signal = controller.signal;
    start(mode);
    fail('');
    const generate = mode === 'generate';
    open('');
    try {
      const { data } = await extractDocument(
        id,
        generate ? { mode, prompt: text } : body,
        signal,
      );
      if (signal.aborted) throw new Error('已取消');
      if (data?.code !== 0 || !data.data)
        throw new Error(data?.message || '抽取失败');
      if (generate) {
        change({ fields: data.data.schema });
        return;
      }
      const output: Result = data.data;
      setSchema(fields ? cfg.fields : []);
      setResult(output);
      setReview('待校对');
      setShow(true);
      onSource(undefined);
    } catch (e) {
      const reason = signal.aborted
        ? '已取消'
        : e instanceof Error
          ? e.message
          : '抽取失败';
      fail(reason);
    } finally {
      start('');
    }
  }
  function submit() {
    try {
      if (modal === '自然语言生成字段') {
        void run('generate');
        return;
      }
      if (modal === '批量编辑') {
        const rows = JSON.parse(text);
        if (!validFields(rows)) throw new Error();
        change({ fields: rows });
      }
      if (modal === '另存为模板') {
        const name = text.trim();
        if (!name || templates.some((t) => t.name === name)) {
          message.error('请使用新的模板名称');
          return;
        }
        void persist(name);
        return;
      }
      if (modal === '删除模板') {
        void persist();
        return;
      }
      if (modal === '编辑字段' && editing && result) {
        const field = schema.find((f) => f.name === editing.name);
        const raw =
          editing.value ??
          (field &&
          ['number', 'boolean', 'object', 'array'].includes(field.type)
            ? 0
            : '');
        const value = !text.trim()
          ? null
          : typeof raw === 'string'
            ? text
            : JSON.parse(text);
        if (
          value !== null &&
          editing.value != null &&
          (typeof value !== typeof raw ||
            Array.isArray(value) !== Array.isArray(raw))
        )
          throw new Error();
        if (field && value != null && !matchesField(field, value))
          throw new Error();
        setResult({
          ...result,
          fields: result.fields.map((v) =>
            v === editing ? { ...v, value, edited: true } : v,
          ),
        });
      }
      if (modal === '确认结果' || modal === '拒绝结果')
        setReview(modal === '确认结果' ? '已确认' : '已拒绝');
      open('');
    } catch {
      message.error('请检查 JSON 格式或字段类型');
    }
  }
  if (!visible) return null;
  const missing = result?.fields.filter((v) => v.value == null) ?? [];
  const incomplete =
    result?.fields.filter((v) => {
      const field = schema.find((f) => f.name === v.name);
      return field && !matchesField(field, v.value);
    }) ?? [];
  const locked = review !== '待校对';
  const isBatch = modal === '批量抽取';
  const isCode = modal === '查看 API 代码';
  const action = (
    <Button size="sm" disabled={!!busy} onClick={() => void run('one')}>
      <Play size={14} />
      {show ? '重新抽取' : '运行抽取'}
    </Button>
  );
  return (
    <div className="flex min-h-0 flex-1 flex-col text-sm text-text-primary">
      {tools &&
        createPortal(
          <>
            <Button
              size="sm"
              variant="outline"
              disabled={!!busy || !knowledgeId}
              onClick={() => dialog('批量抽取')}
            >
              <Zap size={14} />
              批量抽取
            </Button>
            <Button
              size="xs"
              variant="ghost"
              aria-label="配置与开发"
              onClick={() => dialog('配置与开发')}
            >
              <Ellipsis size={16} />
            </Button>
          </>,
          tools,
        )}
      <div className={bar}>
        <div className="flex gap-1 rounded-md bg-bg-card p-0.5">
          <Button
            size="sm"
            variant={!show ? 'default' : 'ghost'}
            onClick={() => {
              setShow(false);
              onSource(undefined);
            }}
          >
            <SlidersHorizontal size={14} />
            抽取配置
          </Button>
          <Button
            size="sm"
            disabled={!result}
            variant={show ? 'default' : 'ghost'}
            onClick={() => setShow(true)}
          >
            <ClipboardList size={14} />
            抽取结果
          </Button>
        </div>
        <select
          aria-label="抽取模板"
          className={control + ' ml-auto max-w-40 truncate'}
          value={template}
          disabled={!!busy}
          onChange={(e) => {
            const name = e.target.value;
            const saved = templates.find((t) => t.id === name);
            setTemplate(saved?.id ?? '');
            set({
              ...initial,
              ...(saved?.config ?? local[name.slice(6)] ?? {}),
            });
            setShow(false);
            onSource(undefined);
            fail('');
          }}
        >
          <option value="">自定义配置</option>
          {templates.map((t) => (
            <option key={t.id} value={t.id}>
              {t.name}
            </option>
          ))}
          {Object.keys(local).map((name) => (
            <option key={'local:' + name} value={'local:' + name}>
              {name}（本地，可另存）
            </option>
          ))}
        </select>
        {show && action}
      </div>
      {error && (
        <p role="alert" className="p-3 text-red-500 wrap-anywhere">
          {error}
        </p>
      )}
      {busy ? (
        <div className="m-auto flex items-center gap-3">
          {busy === 'generate' ? '正在生成字段…' : '正在抽取…'}
          <Button
            size="sm"
            variant="outline"
            onClick={() => task.current?.abort()}
          >
            取消
          </Button>
        </div>
      ) : show && result ? (
        <>
          <Results
            data={result}
            status={review}
            id={id}
            locked={locked}
            select={(v) => onSource(v.source ? { ...v.source } : undefined)}
            edit={(v) => {
              edit(v);
              dialog(
                '编辑字段',
                typeof v.value === 'string'
                  ? v.value
                  : v.value == null
                    ? ''
                    : json(v.value),
              );
            }}
          />
          {incomplete.length > 0 && (
            <div className="px-3 py-2 text-xs text-amber-600 wrap-anywhere">
              请补全必填字段或检查类型　
              {incomplete.map((v) => v.name).join('、')}
            </div>
          )}
          <div className={bar + ' border-t border-b-0 text-xs'}>
            <span
              className={
                review === '已确认' ? 'text-emerald-600' : 'text-amber-600'
              }
            >
              {review}
            </span>
            已提取 {result.fields.length - missing.length}/
            {result.fields.length}
            <span className="ml-auto" />
            {locked ? (
              <Button size="sm" onClick={() => setReview('待校对')}>
                重新校对
              </Button>
            ) : (
              <>
                <Button
                  size="sm"
                  variant="outline"
                  onClick={() => dialog('拒绝结果')}
                >
                  拒绝
                </Button>
                <Button
                  size="sm"
                  disabled={!!incomplete.length}
                  onClick={() => dialog('确认结果')}
                >
                  确认结果
                </Button>
              </>
            )}
          </div>
        </>
      ) : (
        <>
          <div className="min-h-0 flex-1 overflow-auto p-4">
            <div className="mb-4 flex flex-wrap items-center gap-2">
              {(['fields', 'prompt'] as const).map((mode) => (
                <Button
                  key={mode}
                  size="sm"
                  variant={cfg.mode === mode ? 'outline' : 'ghost'}
                  onClick={() => change({ mode })}
                >
                  {mode === 'fields' ? '字段模式' : 'Prompt 模式'}
                </Button>
              ))}
              <span className="ml-auto" />
              {fields && (
                <>
                  <Button
                    size="sm"
                    variant="ghost"
                    onClick={() => dialog('批量编辑', json(cfg.fields))}
                  >
                    批量编辑
                  </Button>
                  <Button
                    size="sm"
                    variant="outline"
                    onClick={() => dialog('自然语言生成字段')}
                  >
                    自然语言生成字段
                  </Button>
                </>
              )}
            </div>
            {fields ? (
              <>
                <h3 className="mb-3 font-semibold">
                  字段结构{' '}
                  <small className="ml-1 font-normal text-text-secondary">
                    {cfg.fields.length} / 100
                  </small>
                </h3>
                <div className="overflow-auto rounded-lg border border-border-button">
                  <FieldList
                    rows={cfg.fields}
                    change={(rows) => change({ fields: rows })}
                  />
                </div>
              </>
            ) : (
              <>
                <textarea
                  className={control + ' h-60 w-full py-3'}
                  maxLength={5000}
                  placeholder="描述要从当前文档提取的字段和格式要求，结果将以 JSON 返回。"
                  value={cfg.prompt}
                  onChange={(e) => change({ prompt: e.target.value })}
                />
                <p className="text-right text-xs text-text-secondary">
                  {cfg.prompt.length} / 5000
                </p>
              </>
            )}
            <h3 className="mt-6 mb-3 font-semibold">抽取设置</h3>
            <div className="grid gap-4 @lg:grid-cols-2">
              <label className="flex cursor-pointer items-start gap-2">
                <input
                  className="mt-1 shrink-0"
                  type="checkbox"
                  aria-label="原文溯源"
                  checked={cfg.evidence}
                  onChange={(e) => change({ evidence: e.target.checked })}
                />
                <span>
                  原文溯源
                  <span className="mt-1 block text-xs leading-5 text-text-secondary">
                    保留字段对应的原文片段和位置。点击有来源的字段，可定位并高亮原文。
                  </span>
                </span>
              </label>
              <label className="flex cursor-pointer items-start gap-2">
                <input
                  className="mt-1 shrink-0"
                  type="checkbox"
                  aria-label="抽取说明"
                  checked={cfg.explain}
                  onChange={(e) => change({ explain: e.target.checked })}
                />
                <span>
                  抽取说明
                  <span className="mt-1 block text-xs leading-5 text-text-secondary">
                    由模型说明字段的提取依据、格式转换或未提取原因，方便人工校对。
                  </span>
                </span>
              </label>
            </div>
            <div className="mt-4 flex items-center gap-2">
              页码范围{' '}
              {(['from', 'to'] as const).map((k) => (
                <input
                  key={k}
                  className={control + ' w-20'}
                  type="number"
                  min={1}
                  placeholder={k === 'from' ? '首页' : '末页'}
                  value={cfg[k] ?? ''}
                  onChange={(e) =>
                    change({
                      [k]: e.target.value ? Number(e.target.value) : undefined,
                    })
                  }
                />
              ))}
            </div>
          </div>
          <div className={bar + ' border-t border-b-0'}>
            <span className="mr-auto text-xs text-text-secondary">
              使用知识库所属空间的默认对话模型
            </span>
            <Button
              size="sm"
              variant="outline"
              disabled={!valid}
              onClick={() => dialog('另存为模板')}
            >
              <Save size={14} />
              另存为模板
            </Button>
            {action}
          </div>
        </>
      )}
      <Dialog
        open={!!modal}
        onOpenChange={(v) => {
          if (!v && !busy) open('');
        }}
      >
        <DialogContent
          className={
            isBatch
              ? 'max-h-[85vh] w-[92vw] max-w-[1050px] grid-cols-[minmax(0,1fr)] overflow-auto'
              : 'max-h-[85vh] max-w-[min(92vw,580px)] overflow-auto'
          }
        >
          <DialogTitle>{modal}</DialogTitle>
          {modal === '配置与开发' ? (
            <>
              <Button variant="outline" onClick={() => dialog('查看 API 代码')}>
                查看 API 代码
              </Button>
              <Button
                variant="outline"
                onClick={() => download(body, 'extraction-config')}
              >
                导出当前配置
              </Button>
              <Button
                variant="outline"
                disabled={!current}
                onClick={() => dialog('删除模板')}
              >
                删除模板
              </Button>
              <p className="text-xs text-text-secondary">
                模板保存到个人账号，可跨知识库复用。批量结果可在历史记录中查看，单份校对结果请及时下载。
              </p>
            </>
          ) : isBatch ? (
            <BatchPanel kb={knowledgeId} config={body} valid={valid} />
          ) : isCode ? (
            <>
              <pre className="max-h-80 overflow-auto text-xs select-text">
                {apiCode}
              </pre>
              <Button onClick={() => copy(apiCode)}>复制代码</Button>
            </>
          ) : (
            <>
              {modal === '另存为模板' ? (
                <input
                  className={control}
                  placeholder="模板名称（本人跨知识库使用）"
                  value={text}
                  onChange={(e) => write(e.target.value)}
                />
              ) : modal === '删除模板' ? (
                <p className="wrap-anywhere">删除模板「{current?.name}」？</p>
              ) : modal.endsWith('结果') ? (
                <p className="wrap-anywhere">
                  {missing.length
                    ? '空值字段为 ' +
                      missing.map((v) => v.name).join('、') +
                      '。'
                    : ''}
                  本次校对仅在本页保留，是否继续？
                </p>
              ) : (
                <>
                  <p className="text-sm wrap-anywhere">
                    {modal === '编辑字段'
                      ? editing?.name
                      : modal === '批量编辑'
                        ? '编辑字段定义 JSON'
                        : '描述要抽取的字段，生成后会替换当前字段。'}
                  </p>
                  <textarea
                    className={control + ' h-52 py-2'}
                    value={text}
                    onChange={(e) => write(e.target.value)}
                  />
                </>
              )}
              <Button
                disabled={
                  saving || (modal === '自然语言生成字段' && !text.trim())
                }
                onClick={submit}
              >
                确定
              </Button>
            </>
          )}
        </DialogContent>
      </Dialog>
    </div>
  );
}
