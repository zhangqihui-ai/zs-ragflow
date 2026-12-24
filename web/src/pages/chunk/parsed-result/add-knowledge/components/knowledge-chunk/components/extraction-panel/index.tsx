import { Button } from '@/components/ui/button';
import { Checkbox } from '@/components/ui/checkbox';
import { Dialog, DialogContent, DialogTitle } from '@/components/ui/dialog';
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu';
import message from '@/components/ui/message';
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select';
import {
  Tooltip,
  TooltipContent,
  TooltipTrigger,
} from '@/components/ui/tooltip';
import { useGetKnowledgeSearchParams } from '@/hooks/route-hook';
import { useFetchUserInfo } from '@/hooks/use-user-setting-request';
import type { IParsedMarkdownBlock } from '@/interfaces/database/dataset';
import { cn } from '@/lib/utils';
import {
  deleteExtractionTemplate,
  extractDocument,
  getDocumentExtraction,
  listExtractionTemplates,
  saveDocumentExtraction,
  saveExtractionTemplate,
  updateExtractionTemplate,
} from '@/services/knowledge-service';
import api from '@/utils/api';
import {
  CircleHelp,
  ClipboardList,
  Code2,
  Download,
  Ellipsis,
  Play,
  Save,
  SlidersHorizontal,
  Sparkles,
  Trash2,
  Zap,
} from 'lucide-react';
import { useEffect, useMemo, useRef, useState } from 'react';
import { createPortal } from 'react-dom';
import { BatchPanel } from './batch';
import {
  bar,
  control,
  defaultFields,
  FieldList,
  filledFields,
  matchesField,
  padFields,
  validFields,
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
};
const initial: Config = {
  mode: 'fields',
  fields: defaultFields(),
  prompt: '',
  evidence: true,
  explain: false,
};
const CUSTOM_TEMPLATE_VALUE = '__custom__';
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
  docName,
  visible,
  tools,
  selectedFieldIndex,
  onSource,
  onSourcesChange,
}: {
  id: string;
  docName?: string;
  visible: boolean;
  tools: HTMLElement | null;
  selectedFieldIndex?: { index: number; seq: number };
  onSource: (b?: IParsedMarkdownBlock) => void;
  onSourcesChange: (blocks: IParsedMarkdownBlock[]) => void;
}) {
  const { knowledgeId } = useGetKnowledgeSearchParams();
  const { data: user } = useFetchUserInfo();
  const key =
    user?.id && knowledgeId ? 'extraction:' + user.id + ':' + knowledgeId : '';
  const [template, setTemplate] = useState('');
  const [templateDirty, setTemplateDirty] = useState(false);
  const [templates, setTemplates] = useState<Template[]>([]);
  const [saving, setSaving] = useState(false);
  const [local, setLocal] = useState<Record<string, Config>>({});
  const [schema, setSchema] = useState<Field[]>([]);
  const [cfg, set] = useState(initial);
  const [result, setResult] = useState<Result>();
  const [review, setReview] = useState('待校对');
  const [show, setShow] = useState(false);
  const [activeFieldName, setActiveFieldName] = useState('');
  const [fieldScrollTarget, setFieldScrollTarget] = useState<{
    name: string;
    seq: number;
  }>();
  const [modal, open] = useState('');
  const [text, write] = useState('');
  const [editing, edit] = useState<Value>();
  const [busy, start] = useState('');
  const [error, fail] = useState('');
  const hydrated = useRef(false);
  const task = useRef<AbortController>();
  useEffect(() => () => task.current?.abort(), []);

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
    if (!hydrated.current && id) {
      hydrated.current = true;
      getDocumentExtraction(id)
        .then(({ data }) => {
          if (!active || data?.code !== 0 || !data.data) return;
          const saved = data.data as {
            template_id?: string;
            review_status?: string;
            config?: Partial<Config>;
            result?: Result;
          };
          const savedCfg: Config = {
            ...initial,
            ...(saved.config ?? {}),
          };
          set({ ...savedCfg, fields: padFields(savedCfg.fields) });
          setTemplate(saved.template_id ?? '');
          setTemplateDirty(false);
          setSchema(
            savedCfg.mode === 'fields' ? filledFields(savedCfg.fields) : [],
          );
          if (saved.result) {
            setResult(saved.result);
            setReview(saved.review_status || '待校对');
            setShow(true);
          }
        })
        .catch(() => {
          hydrated.current = false;
        });
    }
    return () => {
      active = false;
    };
  }, [visible, key, id]);

  // Publish all extracted evidence blocks to the left PDF preview so clicking
  // any highlighted box on the PDF can reverse-locate the matching field row.
  const allSourceBlocks = useMemo(() => {
    if (!visible || !show || !result?.fields?.length) return [];
    const blocks: IParsedMarkdownBlock[] = [];
    result.fields.forEach((v, i) => {
      if (v.source) {
        blocks.push({
          ...v.source,
          index: i,
          markdown: v.quote ? `${v.name}：${v.quote}` : v.name,
        });
      }
    });
    return blocks;
  }, [visible, show, result]);

  useEffect(() => {
    onSourcesChange(allSourceBlocks);
  }, [allSourceBlocks, onSourcesChange]);

  // Reverse locate: when user clicks a highlighted region on the left PDF,
  // focus and scroll to the corresponding extracted field on the right.
  useEffect(() => {
    if (!selectedFieldIndex || !result?.fields?.length) return;
    const field = result.fields[selectedFieldIndex.index];
    if (!field) return;
    setShow(true);
    setActiveFieldName(field.name);
    setFieldScrollTarget({ name: field.name, seq: selectedFieldIndex.seq });
  }, [selectedFieldIndex, result]);

  const current = templates.find((t) => t.id === template);
  const fields = cfg.mode === 'fields';
  const filled = filledFields(cfg.fields);
  const body = {
    ...cfg,
    fields: fields ? filled : undefined,
    prompt: fields ? undefined : cfg.prompt,
    template_id: template || undefined,
  };
  const valid = fields ? validFields(filled) : !!cfg.prompt.trim();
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
    if (template) setTemplateDirty(true);
    fail('');
  }

  function handleSelectTemplate(value: string) {
    if (value === CUSTOM_TEMPLATE_VALUE) {
      setTemplate('');
      setTemplateDirty(false);
      set(initial);
      setShow(false);
      onSource(undefined);
      fail('');
      return;
    }
    const saved = templates.find((t) => t.id === value);
    setTemplate(saved?.id ?? '');
    setTemplateDirty(false);
    const next: Config = {
      ...initial,
      ...(saved?.config ?? local[value.slice(6)] ?? {}),
    };
    set({ ...next, fields: padFields(next.fields) });
    setShow(false);
    onSource(undefined);
    fail('');
  }

  async function persist(
    action: 'create' | 'update' | 'delete',
    name?: string,
  ) {
    setSaving(true);
    try {
      if (action === 'update' && current) {
        const { data } = await updateExtractionTemplate(
          current.id,
          current.name,
          body,
        );
        if (data.code !== 0) {
          message.error(data.message || '更新模板失败');
          return;
        }
        setTemplates((prev) =>
          prev.map((t) => (t.id === current.id ? data.data : t)),
        );
        setTemplateDirty(false);
        message.success(`已更新模板「${current.name}」`);
        return;
      }
      const { data } =
        action === 'create' && name
          ? await saveExtractionTemplate(name, body)
          : await deleteExtractionTemplate(template);
      if (data.code !== 0) {
        message.error(data.message || '模板操作失败');
        return;
      }
      if (action === 'create') {
        setTemplates((prev) => [...prev, data.data]);
        setTemplate(data.data.id);
        setTemplateDirty(false);
      } else {
        setTemplates((prev) => prev.filter((t) => t.id !== template));
        setTemplate('');
        setTemplateDirty(false);
      }
      open('');
      message.success(
        action === 'create' ? '模板已保存，可在其他知识库中选择' : '已删除模板',
      );
    } catch {
      message.error('模板操作失败，请重试');
    } finally {
      setSaving(false);
    }
  }

  async function saveReviewState(nextResult: Result, nextReview: string) {
    try {
      const { data } = await saveDocumentExtraction(id, {
        template_id: template || undefined,
        review_status: nextReview,
        config: body,
        result: nextResult,
      });
      if (data?.code !== 0) {
        message.error(data?.message || '保存校对结果失败');
      }
    } catch {
      message.error('保存校对结果失败，请重试');
    }
  }

  async function run(mode: 'one' | 'generate') {
    if (mode !== 'generate' && !valid) {
      message.error('请填写抽取要求或完整且不重复的字段名');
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
      setSchema(fields ? filled : []);
      setResult(output);
      setReview('待校对');
      setActiveFieldName('');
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

  function handleInlineSave(target: Value, nextValue: unknown) {
    if (!result) return;
    const field = schema.find((f) => f.name === target.name);
    if (field && nextValue != null && !matchesField(field, nextValue)) {
      message.error('字段值类型与定义不匹配');
      return;
    }
    const nextResult: Result = {
      ...result,
      fields: result.fields.map((v) =>
        v === target ? { ...v, value: nextValue, edited: true } : v,
      ),
    };
    setResult(nextResult);
    void saveReviewState(nextResult, review);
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
        void persist('create', name);
        return;
      }
      if (modal === '删除模板') {
        void persist('delete');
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
        const nextResult = {
          ...result,
          fields: result.fields.map((v) =>
            v === editing ? { ...v, value, edited: true } : v,
          ),
        };
        setResult(nextResult);
        void saveReviewState(nextResult, review);
      }
      if ((modal === '确认结果' || modal === '拒绝结果') && result) {
        const nextReview = modal === '确认结果' ? '已确认' : '已拒绝';
        setReview(nextReview);
        void saveReviewState(result, nextReview);
      }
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
  const primaryBtnClass =
    'h-8 gap-1.5 px-3 text-xs bg-[var(--creation-primary)] text-[var(--creation-on-primary)] hover:opacity-90';
  const action = (
    <Button
      size="xs"
      className={primaryBtnClass}
      disabled={!!busy}
      onClick={() => void run('one')}
    >
      <Play size={13} />
      {show ? '重新抽取' : '运行抽取'}
    </Button>
  );

  return (
    <div className="flex min-h-0 flex-1 flex-col bg-bg-base text-sm text-text-primary">
      {tools &&
        createPortal(
          <>
            <Button
              size="xs"
              variant="outline"
              className="h-7 gap-1 px-2.5 text-xs"
              disabled={!!busy || !knowledgeId}
              onClick={() => dialog('批量抽取')}
            >
              <Zap size={13} />
              批量抽取
            </Button>
            <DropdownMenu>
              <DropdownMenuTrigger asChild>
                <Button size="icon-xs" variant="ghost" aria-label="更多操作">
                  <Ellipsis size={16} />
                </Button>
              </DropdownMenuTrigger>
              <DropdownMenuContent align="end" className="w-44">
                <DropdownMenuItem onSelect={() => dialog('查看 API 代码')}>
                  <Code2 className="mr-2 size-4" />
                  查看 API 代码
                </DropdownMenuItem>
                <DropdownMenuItem
                  onSelect={() => download(body, 'extraction-config')}
                >
                  <Download className="mr-2 size-4" />
                  导出当前配置
                </DropdownMenuItem>
                <DropdownMenuSeparator />
                <DropdownMenuItem
                  disabled={!current}
                  onSelect={() => dialog('删除模板')}
                >
                  <Trash2 className="mr-2 size-4" />
                  删除当前模板
                </DropdownMenuItem>
              </DropdownMenuContent>
            </DropdownMenu>
          </>,
          tools,
        )}
      <div className={bar}>
        <div
          role="tablist"
          aria-label="智能抽取视图"
          className="inline-flex shrink-0 items-center gap-0.5 rounded-md bg-bg-card p-0.5"
        >
          <button
            type="button"
            role="tab"
            aria-selected={!show}
            onClick={() => {
              setShow(false);
              onSource(undefined);
            }}
            className={cn(
              'inline-flex h-7 items-center gap-1.5 rounded px-2.5 text-xs transition-colors whitespace-nowrap',
              !show
                ? 'bg-[var(--creation-primary)] font-medium text-[var(--creation-on-primary)] shadow-xs'
                : 'text-text-secondary hover:text-text-primary',
            )}
          >
            <SlidersHorizontal size={13} />
            抽取配置
          </button>
          <button
            type="button"
            role="tab"
            aria-selected={show}
            disabled={!result}
            onClick={() => setShow(true)}
            className={cn(
              'inline-flex h-7 items-center gap-1.5 rounded px-2.5 text-xs transition-colors whitespace-nowrap disabled:cursor-not-allowed disabled:opacity-45',
              show
                ? 'bg-[var(--creation-primary)] font-medium text-[var(--creation-on-primary)] shadow-xs'
                : 'text-text-secondary hover:text-text-primary',
            )}
          >
            <ClipboardList size={13} />
            抽取结果
          </button>
        </div>
        <div className="ml-auto flex items-center gap-1.5">
          <Select
            value={template || CUSTOM_TEMPLATE_VALUE}
            disabled={!!busy}
            onValueChange={handleSelectTemplate}
          >
            <SelectTrigger
              aria-label="抽取模板"
              className="h-8 w-auto min-w-28 max-w-44 bg-[var(--surface)] px-2.5 text-xs"
            >
              <SelectValue placeholder="选择模板" />
            </SelectTrigger>
            <SelectContent align="end">
              <SelectItem value={CUSTOM_TEMPLATE_VALUE} className="text-xs">
                自定义配置
              </SelectItem>
              {templates.map((t) => (
                <SelectItem key={t.id} value={t.id} className="text-xs">
                  {t.id === template && templateDirty ? `${t.name} *` : t.name}
                </SelectItem>
              ))}
              {Object.keys(local).map((name) => (
                <SelectItem
                  key={'local:' + name}
                  value={'local:' + name}
                  className="text-xs"
                >
                  {name}（本地，可另存）
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
          {show && action}
        </div>
      </div>
      {error && (
        <p
          role="alert"
          className="border-b border-border-button bg-[var(--surface)] px-3 py-2 text-xs text-state-error wrap-anywhere"
        >
          {error}
        </p>
      )}
      {busy ? (
        <div className="m-auto flex items-center gap-3 text-xs text-text-secondary">
          {busy === 'generate' ? '正在生成字段…' : '正在抽取…'}
          <Button
            size="xs"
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
            schema={schema}
            docName={docName}
            status={review}
            id={id}
            activeName={activeFieldName}
            scrollTarget={fieldScrollTarget}
            locked={locked}
            select={(v, fieldIndex) => {
              setActiveFieldName(v.name);
              onSource(
                v.source ? { ...v.source, index: fieldIndex } : undefined,
              );
            }}
            onInlineSave={handleInlineSave}
            editComplex={(v) => {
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
            <div className="border-t border-border-button bg-[var(--surface)] px-3 py-2 text-xs text-state-warning wrap-anywhere">
              请补全必填字段或检查类型　
              {incomplete.map((v) => v.name).join('、')}
            </div>
          )}
          <div className={bar + ' border-t border-b-0 text-xs'}>
            <span
              className={cn(
                'font-medium',
                review === '已确认'
                  ? 'text-state-success'
                  : 'text-state-warning',
              )}
            >
              {review}
            </span>
            <span className="text-text-secondary">
              已提取 {result.fields.length - missing.length}/
              {result.fields.length}
            </span>
            <span className="ml-auto" />
            {locked ? (
              <Button
                size="xs"
                variant="outline"
                className="h-8 px-3 text-xs"
                onClick={() => {
                  setReview('待校对');
                  if (result) void saveReviewState(result, '待校对');
                }}
              >
                重新校对
              </Button>
            ) : (
              <>
                <Button
                  size="xs"
                  variant="outline"
                  className="h-8 px-3 text-xs"
                  onClick={() => dialog('拒绝结果')}
                >
                  拒绝
                </Button>
                <Button
                  size="xs"
                  className={primaryBtnClass}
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
          <div className="min-h-0 flex-1 overflow-auto p-3.5">
            <div className="mb-3 flex flex-wrap items-center gap-2">
              <div className="inline-flex items-center gap-0.5 rounded-md bg-bg-card p-0.5">
                {(['fields', 'prompt'] as const).map((mode) => (
                  <button
                    key={mode}
                    type="button"
                    onClick={() => change({ mode })}
                    className={cn(
                      'h-7 rounded px-2.5 text-xs transition-colors',
                      cfg.mode === mode
                        ? 'bg-[var(--surface)] font-medium text-text-primary shadow-xs'
                        : 'text-text-secondary hover:text-text-primary',
                    )}
                  >
                    {mode === 'fields' ? '字段模式' : 'Prompt 模式'}
                  </button>
                ))}
              </div>
              <span className="ml-auto" />
              {fields && (
                <>
                  <Button
                    size="xs"
                    variant="ghost"
                    className="h-7 px-2 text-xs text-text-secondary hover:text-text-primary"
                    onClick={() => dialog('批量编辑', json(cfg.fields))}
                  >
                    批量编辑
                  </Button>
                  <Button
                    size="xs"
                    variant="outline"
                    className="h-7 gap-1 px-2.5 text-xs"
                    onClick={() => dialog('自然语言生成字段')}
                  >
                    <Sparkles size={13} />
                    自然语言生成字段
                  </Button>
                </>
              )}
            </div>
            {fields ? (
              <>
                <div className="mb-2 flex items-center justify-between text-xs text-text-secondary">
                  <span>字段结构（{cfg.fields.length} / 100）</span>
                </div>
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
                  className={control + ' h-60 w-full py-2.5 text-sm leading-6'}
                  maxLength={5000}
                  placeholder="描述要从当前文档提取的字段和格式要求，结果将以 JSON 返回。"
                  value={cfg.prompt}
                  onChange={(e) => change({ prompt: e.target.value })}
                />
                <p className="mt-1 text-right text-xs text-text-secondary">
                  {cfg.prompt.length} / 5000
                </p>
              </>
            )}
            <div className="mt-3.5 flex flex-wrap items-center gap-x-5 gap-y-2 rounded-lg border border-border-button bg-[var(--surface)] px-3 py-2.5 text-xs">
              <span className="font-medium text-text-secondary">抽取选项</span>
              <label className="flex cursor-pointer items-center gap-1.5">
                <Checkbox
                  aria-label="原文溯源"
                  checked={cfg.evidence}
                  onCheckedChange={(checked) =>
                    change({ evidence: checked === true })
                  }
                />
                <span>原文溯源</span>
                <Tooltip>
                  <TooltipTrigger asChild>
                    <CircleHelp className="size-3.5 text-text-secondary" />
                  </TooltipTrigger>
                  <TooltipContent className="max-w-64 text-xs">
                    保留字段对应的原文片段与位置，点击字段或左侧原文可双向高亮定位。
                  </TooltipContent>
                </Tooltip>
              </label>
              <label className="flex cursor-pointer items-center gap-1.5">
                <Checkbox
                  aria-label="抽取说明"
                  checked={cfg.explain}
                  onCheckedChange={(checked) =>
                    change({ explain: checked === true })
                  }
                />
                <span>抽取说明</span>
                <Tooltip>
                  <TooltipTrigger asChild>
                    <CircleHelp className="size-3.5 text-text-secondary" />
                  </TooltipTrigger>
                  <TooltipContent className="max-w-64 text-xs">
                    由模型简短说明字段的提取依据、格式转换或未提取原因，方便核对。
                  </TooltipContent>
                </Tooltip>
              </label>
            </div>
          </div>
          <div className={bar + ' border-t border-b-0'}>
            <span className="mr-auto truncate text-xs text-text-secondary">
              {current
                ? templateDirty
                  ? `模板「${current.name}」已修改`
                  : `当前模板：${current.name}`
                : '使用当前空间默认对话模型'}
            </span>
            {current && templateDirty && (
              <Button
                size="xs"
                variant="outline"
                className="h-8 gap-1 px-2.5 text-xs"
                disabled={!valid || saving}
                onClick={() => void persist('update')}
              >
                <Save size={13} />
                更新模板
              </Button>
            )}
            <Button
              size="xs"
              variant="outline"
              className="h-8 gap-1 px-2.5 text-xs"
              disabled={!valid || saving}
              onClick={() => dialog('另存为模板')}
            >
              {!current && <Save size={13} />}
              {current ? '另存为' : '另存为模板'}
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
          {isBatch ? (
            <BatchPanel kb={knowledgeId} config={body} valid={valid} />
          ) : isCode ? (
            <>
              <pre className="max-h-80 overflow-auto rounded-md border border-border-button bg-bg-card p-3 font-mono text-xs select-text">
                {apiCode}
              </pre>
              <Button className={primaryBtnClass} onClick={() => copy(apiCode)}>
                复制代码
              </Button>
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
                <p className="text-sm text-text-secondary wrap-anywhere">
                  删除模板「{current?.name}」？
                </p>
              ) : modal.endsWith('结果') ? (
                <p className="text-sm text-text-secondary wrap-anywhere">
                  {missing.length
                    ? '空值字段为 ' +
                      missing.map((v) => v.name).join('、') +
                      '。'
                    : ''}
                  确认后将保存当前校对状态，是否继续？
                </p>
              ) : (
                <>
                  <p className="text-xs text-text-secondary wrap-anywhere">
                    {modal === '编辑字段'
                      ? editing?.name
                      : modal === '批量编辑'
                        ? '编辑字段定义 JSON'
                        : '描述要抽取的字段，生成后会替换当前字段。'}
                  </p>
                  <textarea
                    className={control + ' h-52 py-2 font-mono text-xs'}
                    value={text}
                    onChange={(e) => write(e.target.value)}
                  />
                </>
              )}
              <Button
                className={primaryBtnClass}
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
