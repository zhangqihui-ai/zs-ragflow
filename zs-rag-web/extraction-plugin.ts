import { resolve } from 'node:path';
import type { Plugin } from 'vite';

// Keep the shared panel's request, validation, review and inline editor code.
export function extractionWorkspace(root: string, original: string): Plugin {
  const chunk = resolve(
    original,
    'src/pages/chunk/parsed-result/add-knowledge/components/knowledge-chunk',
  );
  const panel = resolve(chunk, 'components/extraction-panel');
  const header = resolve(chunk, 'components/document-header.tsx');
  const hooks = resolve(root, 'src/settings/extraction/use-result-rows.ts');
  const reviewSave = resolve(
    root,
    'src/settings/extraction/use-review-save.ts',
  );
  const review = resolve(root, 'src/settings/extraction/review.ts');
  const traces = resolve(root, 'src/settings/extraction/trace.tsx');
  const presentation = resolve(root, 'src/settings/extraction/results.tsx');
  const schemaDialog = resolve(
    root,
    'src/settings/extraction/json-schema-dialog.tsx',
  );
  const aiGenerateDialog = resolve(
    root,
    'src/settings/extraction/ai-generate-dialog.tsx',
  );
  const promptEditor = resolve(
    root,
    'src/settings/extraction/prompt-editor.tsx',
  );
  const extractStream = resolve(
    root,
    'src/settings/extraction/extract-stream.ts',
  );
  const extractProgress = resolve(
    root,
    'src/settings/extraction/extract-progress.tsx',
  );
  return {
    name: 'extraction-workspace',
    enforce: 'pre',
    transform(source, id) {
      if (id !== header && id !== resolve(chunk, 'index.tsx') && !id.startsWith(panel + '/'))
        return;
      function replace(pattern: string | RegExp, next: string) {
        const updated = source.replace(pattern, next);
        if (updated === source)
          throw new Error(
            `Missing extraction layout anchor in ${id}: ${pattern}`,
          );
        source = updated;
      }
      if (id === header) {
        // Keep the shared file details and focus control in separate panes.
        replace('  focused,\n  onToggle,\n', '');
        replace('  focused: boolean;\n  onToggle: () => void;\n', '');
        replace(/  const label = t\(focused.*\n/, '');
        replace('h-[52px] shrink-0 items-center gap-2 border-b border-border-button px-4 py-2',
          'h-12 shrink-0 items-center gap-2 border-b border-border-button px-3 text-sm');
        replace(/<span className="hidden md:inline[^]*?<\/span>/, '');
        replace('<span className="hidden sm:inline">{t(\'chunk.details\')}</span>', '');
        replace('title={t(\'chunk.details\')}', 'aria-label={t(\'chunk.details\')} title={t(\'chunk.details\')}');
        replace(/      <Button\s+size="sm"\s+variant="outline"[^]*$/, `    </div>
          );
        }

        export function FocusButton({ focused, onToggle }: { focused: boolean; onToggle: () => void }) {
          const { t } = useTranslation();
          const label = t(focused ? 'chunk.exitFocus' : 'chunk.focus');
          return (
            <Button size="icon-xs" variant="ghost" aria-label={label} title={label}
              aria-pressed={focused} onClick={onToggle}>
              {focused ? <Minimize /> : <Maximize />}
            </Button>
          );
        }`);
      } else if (id === resolve(chunk, 'index.tsx')) {
        replace("import DocumentHeader from", "import DocumentHeader, { FocusButton } from");
        replace(/        <DocumentHeader[^]*?\/>\n/, '');
        replace('id="artifact-tree"', 'id="artifact-tree" className="flex flex-col"');
        replace('<DocumentViewSwitch', '<DocumentHeader file={file} pages={nav.pages} />\n              <DocumentViewSwitch');
        replace('                  {extracting ? (\n                    <div ref={setTools}',
          '                  <div className="flex min-w-0 items-center gap-1">\n                  {extracting ? (\n                    <div ref={setTools}');
        replace('                </div>\n                <ExtractionPanel',
          '                    <FocusButton focused={focused} onToggle={toggleFocus} />\n                  </div>\n                </div>\n                <ExtractionPanel');
        replace(
          '  function toggleFocus()',
          `  function selectView(event: React.MouseEvent<HTMLButtonElement>) {
          const next = event.currentTarget.value === '1';
          if (!detail && !stacked && !focused && next !== extracting) {
            const layout = group.current?.getLayout();
            if (next && layout?.[0] === 40) group.current?.setLayout([45, 55]);
            if (!next && layout?.[0] === 45) group.current?.setLayout([40, 60]);
          }
          setExtracting(next);
        }
        function toggleFocus()`,
        );
        replace(
          'onClick={() => setExtracting(i === 1)}',
          'value={i} onClick={selectView}',
        );
      } else if (id === resolve(panel, 'fields.tsx')) {
        const picker = JSON.stringify(
          resolve(root, 'src/settings/extraction/field-type.tsx'),
        );
        replace(
          /import \{\s*Select,[\s\S]*?from '@\/components\/ui\/select';/,
          `import { FieldTypePicker, emptyField, type Field } from ${picker};
           export { emptyField, validFields, matchesField, type Field } from ${picker};`,
        );
        replace(/const types = \{[\s\S]*?export const emptyField = [^;]*;/, '');
        replace(/const complex = [^;]*;/, '');
        replace(
          /export function validFields\([\s\S]*?const grid =/,
          'const grid =',
        );
        replace(/const handleTypeChange = [\s\S]*?\n        \};/, '');
        replace(
          /<Select value=\{f.type\}[\s\S]*?<\/Select>/,
          '<FieldTypePicker field={f} nested={nested} patch={patch} />',
        );
        replace(/export function matchesField\([\s\S]*$/, '');
        replace('min-w-[460px]', 'ex-fields');
        replace(
          'grid grid-cols-[minmax(96px,1fr)_104px_minmax(110px,1.5fr)_40px_28px]',
          'ex-field-grid',
        );
      } else if (id === resolve(panel, 'index.tsx')) {
        source =
          `import { ExtractionModelSelect } from ${JSON.stringify(resolve(root, 'src/settings/extraction/model-select.tsx'))};\n` +
          `import { useReviewSave } from ${JSON.stringify(reviewSave)};\n` +
          `import { hasConflict, normalizeResult, traceLocations, revise } from ${JSON.stringify(review)};\n` +
          `import { EmptyExtraction } from ${JSON.stringify(traces)};\n` +
          `import { JsonSchemaDialog } from ${JSON.stringify(schemaDialog)};\n` +
          `import { AiGenerateDialog } from ${JSON.stringify(aiGenerateDialog)};\n` +
          `import { PromptModeEditor } from ${JSON.stringify(promptEditor)};\n` +
          `import { extractDocumentStream, type ExtractionProgress } from ${JSON.stringify(extractStream)};\n` +
          `import { ExtractionProgressView } from ${JSON.stringify(extractProgress)};\n` +
          source;
        replace('type Config = {', 'type Config = {\n  model_id?: string;');
        replace(
          "  function change(patch: Partial<Config>) {",
          `  function changeModel(model_id?: string) {
    change({ model_id });
  }

  function change(patch: Partial<Config>) {`,
        );
        replace(" : '使用当前空间默认对话模型'", " : null");
        replace(
          "const [review, setReview] = useState('待校对');",
          `const [review, setReview] = useState('待校对');
  const persistence = useReviewSave(id, saveDocumentExtraction, setReview);`,
        );
        replace(
          /  async function saveReviewState\([\s\S]*?\n  \}\n/,
          '  const saveReviewState = persistence.save;\n',
        );
        replace(
          'setResult(saved.result);',
          'persistence.bind(saved.result); setResult(normalizeResult(saved.result));',
        );
        replace(
          'setResult(output);',
          'persistence.bind(output); setResult(normalizeResult(output)); setFieldScrollTarget(undefined);',
        );
        replace(
          /const allSourceBlocks = useMemo\(\(\) => \{[\s\S]*?\}, \[visible, show, result\]\);/,
          `const traces = useMemo(() => traceLocations(visible && show ? result?.fields ?? [] : []), [visible, show, result]);
  const allSourceBlocks = traces.blocks;
  function locateEvidence(source) {
    const location = traces.locations.get(source);
    if (location) onSource({ ...source, index: location.index });
  }
  function configure() {
    setShow(false);
    onSource(undefined);
  }`,
        );
        replace(
          'const field = result.fields[selectedFieldIndex.index];',
          `const hit = [...traces.locations].find(([, location]) => location.index === selectedFieldIndex.index);
    if (!hit) return;
    const field = result.fields[hit[1].fieldIndex];`,
        );
        replace(
          'seq: selectedFieldIndex.seq });',
          'seq: selectedFieldIndex.seq, target:hit[0] });',
        );
        replace(
          '}, [selectedFieldIndex, result]);',
          '}, [selectedFieldIndex]);',
        );
        replace(
          'function handleInlineSave(target: Value, nextValue: unknown)',
          'function handleInlineSave(target: Value, nextValue: unknown, member?: string)',
        );
        replace(
          'v === target ? { ...v, value: nextValue, edited: true } : v',
          'v === target ? revise(v, nextValue, member) : v',
        );
        replace(
          'v === editing ? { ...v, value, edited: true } : v',
          'v === editing ? revise(v, value) : v',
        );
        replace(
          'if (field && nextValue != null && !matchesField(field, nextValue))',
          'if (member === undefined && field && nextValue != null && !matchesField(field, nextValue))',
        );
        replace(
          'const missing = result?.fields.filter',
          'const conflicts = result?.fields.filter(hasConflict) ?? [];\n  const missing = result?.fields.filter',
        );
        replace(
          'setReview(nextReview);\n        void saveReviewState(result, nextReview);',
          'saveReviewState(result, nextReview, true);',
        );
        replace(
          "setReview('待校对');\n                  if (result) void saveReviewState(result, '待校对');",
          "if (result) saveReviewState(result, '待校对', true);",
        );
        replace(
          'locked={locked}',
          'locked={locked || persistence.transitioning}',
        );
        replace(
          'disabled={!!busy}',
          'disabled={!!busy || persistence.unsaved}',
        );
        replace(
          'disabled={!!incomplete.length}',
          'disabled={!!incomplete.length || !!conflicts.length || persistence.unsaved}',
        );
        replace(
          "onClick={() => dialog('拒绝结果')}",
          "disabled={persistence.unsaved} onClick={() => dialog('拒绝结果')}",
        );
        replace(
          'className="h-8 px-3 text-xs"\n                onClick={() => {',
          'className="h-8 px-3 text-xs" disabled={persistence.unsaved}\n                onClick={() => {',
        );
        replace(
          '{error && (',
          `{persistence.error && (
        <div className="ex-save-error" role="alert">
          <span>{persistence.error}</span>
          <Button size="xs" variant="outline" onClick={persistence.retry}>重试保存</Button>
        </div>
      )}
      {error && (`,
        );
        replace(
          '            {locked ? (',
          `            <span role="status" className="text-text-secondary">
              {persistence.status === 'saving' ? '保存中…' : persistence.status === 'saved' ? '已保存' : persistence.status === 'failed' ? '未保存' : ''}
            </span>
            {locked ? (`,
        );
        replace(
          "import { useEffect, useMemo, useRef, useState } from 'react';",
          "import { useCallback, useEffect, useMemo, useRef, useState } from 'react';",
        );
        replace(
          "  const [modal, open] = useState('');",
          `  const [modal, open] = useState('');
  const [schemaModalOpen, setSchemaModalOpen] = useState(false);
  const [aiGenerateOpen, setAiGenerateOpen] = useState(false);
  const [schemaDescription, setSchemaDescription] = useState<string>();`,
        );
        replace(
          "  const [busy, start] = useState('');",
          `  const [busy, start] = useState('');
  const [extractProgress, setExtractProgress] = useState<ExtractionProgress | null>(null);`,
        );
        replace(
          "  async function run(mode: 'one' | 'generate') {",
          "  async function run(mode: 'one' | 'generate', customPrompt?: string) {",
        );
        replace(
          `    start(mode);
    fail('');
    const generate = mode === 'generate';
    open('');
    try {
      const { data } = await extractDocument(
        id,
        generate ? { mode, prompt: text } : body,
        signal,
      );`,
          `    start(mode);
    setExtractProgress(null);
    fail('');
    const generate = mode === 'generate';
    open('');
    try {
      const { data } = generate
        ? await extractDocument(id, { mode, prompt: customPrompt ?? text, model_id: cfg.model_id }, signal)
        : await extractDocumentStream<Result>(
            api.documentExtract(id),
            body,
            signal,
            setExtractProgress,
          );`,
        );
        replace(
          `    } finally {
      start('');
    }`,
          `    } finally {
      start('');
      setExtractProgress(null);
    }`,
        );
        replace(
          `      {busy ? (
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
      ) : show && result ? (`,
          `      {busy ? (
        <ExtractionProgressView
          busy={busy}
          progress={extractProgress}
          onCancel={handleCancelExtraction}
        />
      ) : show && result ? (`,
        );
        replace(
          `    if (value === CUSTOM_TEMPLATE_VALUE) {
      setTemplate('');
      setTemplateDirty(false);`,
          `    if (value === CUSTOM_TEMPLATE_VALUE) {
      setTemplate('');
      setTemplateDirty(false);
      setSchemaDescription(undefined);`,
        );
        replace(
          `    setTemplate(saved?.id ?? '');
    setTemplateDirty(false);`,
          `    setTemplate(saved?.id ?? '');
    setTemplateDirty(false);
    setSchemaDescription(undefined);`,
        );
        replace(
          `      if (generate) {
        change({ fields: data.data.schema });`,
          `      if (generate) {
        setSchemaDescription(undefined);
        change({ fields: data.data.schema });`,
        );
        replace(
          `      if (modal === '批量编辑') {
        const rows = JSON.parse(text);
        if (!validFields(rows)) throw new Error();
        change({ fields: rows });
      }`,
          '',
        );
        replace(
          '  function submit() {',
          `  const handleOpenSchemaDialog = useCallback(() => {
    setSchemaModalOpen(true);
  }, []);

  const handleOpenAiGenerate = useCallback(() => {
    setAiGenerateOpen(true);
  }, []);

  const handleRunAiGenerate = useCallback(
    (generatedPrompt: string) => {
      void run('generate', generatedPrompt);
    },
    [id, body, cfg, template],
  );

  const handlePromptChange = useCallback(
    (nextPrompt: string) => {
      set((prev) => ({ ...prev, prompt: nextPrompt }));
      if (template) setTemplateDirty(true);
      fail('');
    },
    [template],
  );

  const handleCancelExtraction = useCallback(() => {
    task.current?.abort();
  }, []);

  const handleApplyJsonSchema = useCallback(
    (nextFields: Field[], nextDescription?: string) => {
      setSchemaDescription(nextDescription);
      set((prev) => ({ ...prev, fields: nextFields }));
      if (template) setTemplateDirty(true);
      fail('');
    },
    [template],
  );

  function submit() {`,
        );
        replace(
          "onClick={() => dialog('批量编辑', json(cfg.fields))}",
          'onClick={handleOpenSchemaDialog}',
        );
        replace(
          `                      : modal === '批量编辑'
                        ? '编辑字段定义 JSON'
                        : '描述要抽取的字段，生成后会替换当前字段。'}`,
          "                      : '描述要抽取的字段，生成后会替换当前字段。'}",
        );
        replace(
          `            ) : (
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
            )}`,
          `            ) : (
              <PromptModeEditor
                docId={id}
                modelId={cfg.model_id}
                endpoint={api.documentExtract(id)}
                value={cfg.prompt}
                controlClassName={control}
                onChange={handlePromptChange}
              />
            )}`,
        );
        replace(
          "onClick={() => dialog('自然语言生成字段')}",
          'onClick={handleOpenAiGenerate}',
        );
        replace(
          `        </DialogContent>
      </Dialog>
    </div>`,
          `        </DialogContent>
      </Dialog>
      <JsonSchemaDialog
        open={schemaModalOpen}
        fields={filled}
        rootDescription={schemaDescription}
        onOpenChange={setSchemaModalOpen}
        onApply={handleApplyJsonSchema}
      />
      <AiGenerateDialog
        open={aiGenerateOpen}
        docId={id}
        modelId={cfg.model_id}
        endpoint={api.documentExtract(id)}
        onOpenChange={setAiGenerateOpen}
        onGenerate={handleRunAiGenerate}
      />
    </div>`,
        );
        replace(
          'flex min-h-0 flex-1 flex-col bg-bg-base text-sm',
          'ex-workspace flex min-h-0 flex-1 flex-col text-sm',
        );
        replace(
          'data={result}',
          'data={result} invalid={incomplete} onLocate={locateEvidence}',
        );
        replace(
          ') : show && result ? (',
          ') : show && result && !result.fields.length ? (<EmptyExtraction onConfigure={configure} />) : show && result ? (',
        );
        replace(
          /\{incomplete.length > 0 && \([\s\S]*?\{incomplete.map[^\n]*\n\s*<\/div>\s*\)\}/,
          '',
        );
        replace(
          /<span className="text-text-secondary">\s*已提取 [\s\S]*?<\/span>/,
          `{conflicts.length > 0 && <span className="ex-warning">{conflicts.length} 项冲突待核对</span>}
          {incomplete.length > 0 && (
          <span className="ex-warning" title={incomplete.map(v => v.name).join('、')}>
            {incomplete.length} 项待校验
          </span>
        )}`,
        );
        replace(
          'className="mb-3 flex flex-wrap items-center gap-2"',
          'className="ex-config"',
        );
        replace(
          '<span className="ml-auto" />\n              {fields &&',
          `<ExtractionModelSelect value={cfg.model_id} onChange={changeModel} disabled={!!busy} />
              {fields && <strong>抽取字段 <small>{cfg.fields.length} / 100</small></strong>}
              {fields &&`,
        );
        replace(
          /<div className="mb-2 flex items-center justify-between text-xs text-text-secondary">\s*<span>字段结构[^<]*<\/span>\s*<\/div>/,
          '',
        );
        replace(
          '自然语言生成字段\n                  </Button>',
          'AI 生成\n                  </Button>',
        );
        replace(
          'mt-3.5 flex flex-wrap items-center gap-x-5 gap-y-2 rounded-lg border border-border-button bg-[var(--surface)] px-3 py-2.5 text-xs',
          'ex-options',
        );
        replace(
          '<span className="font-medium text-text-secondary">抽取选项</span>',
          '',
        );
      } else if (id === resolve(panel, 'batch.tsx')) {
        replace(
          'const data = detail.items.map((item) => {',
          `const conflicts = detail.items.map(item =>
    (item.result?.fields ?? []).map(conflictSummary).filter(Boolean).join('；'));
  const hasConflicts = conflicts.some(Boolean);
  const data = detail.items.map((item) => {`,
        );
        replace(
          "'失败原因', ...names",
          "'失败原因', ...(hasConflicts ? ['候选冲突'] : []), ...names",
        );
        replace(
          "item.error ?? '',",
          "item.error ?? '', ...(hasConflicts ? [conflicts[i]] : []),",
        );
        return (
          `import { conflictSummary } from ${JSON.stringify(review)};\n` +
          source
        );
      } else if (id === resolve(panel, 'result.tsx')) {
        replace("'人工修订'],", "'人工修订', '引文匹配', '候选冲突'],");
        replace(
          "field.edited ? '是' : '',",
          `field.edited ? '是' : '',
        field.match ? Grades[field.match] : (field.source ? Grades.unverified : ''),
        conflictSummary(field),`,
        );
        replace(
          '{ wch: 30 },\n      { wch: 10 },',
          '{ wch: 30 }, { wch: 10 }, { wch: 14 }, { wch: 48 },',
        );
        replace(
          "if (targetType === 'number') {",
          "if (targetType === 'number' || targetType === 'integer') {",
        );
        replace(
          'if (!Number.isFinite(parsed)) {',
          `if (targetType === 'integer' && !Number.isSafeInteger(parsed)) {
      return { ok: false, message: '请输入有效的安全整数' };
    }
    if (!Number.isFinite(parsed)) {`,
        );
        replace(
          'export function Results({',
          'export function Results({ invalid, onLocate,',
        );
        replace('  data: Result;', '  invalid: Value[]; data: Result;');
        replace(
          /const \[hide, setHide\][\s\S]*?const \[inlineEditing,/,
          `const state = useResultRows(data.fields, invalid, scrollTarget);
  const { view, rows: indexedRows } = state;
  const [inlineEditing,`,
        );
        replace(
          /const indexedRows = data.fields[\s\S]*?function startInlineEdit/,
          'function startInlineEdit',
        );
        replace(
          /<div className=\{bar\}>[\s\S]*?<div className="min-h-0 flex-1 overflow-auto p-3.5">/,
          `<ResultToolbar state={state} model={data.model}
          copyJson={() => copy(json(output))}
          downloadJson={() => download(output, (docName || id) + '-extraction')}
          exportExcel={() => void exportSingleExcel(data, docName || id)}
        />
        <div className="ex-scroll">`,
        );
        replace(
          /<div className="mb-2.5 flex items-center gap-2">[\s\S]*?\{indexedRows.length === 0/,
          `<div className="ex-table" data-locked={locked}>
              <ResultHeader locked={locked} />
              {indexedRows.length === 0`,
        );
        replace('没有非空字段', '暂无符合条件的字段');
        replace('scroll-mt-4 flex items-stretch', 'ex-row flex items-stretch');
        replace(
          'flex min-w-0 flex-1 cursor-pointer items-stretch',
          'ex-cells cursor-pointer',
        );
        replace('w-1/4 shrink-0 border-r', 'ex-name border-r');
        replace(
          'min-w-0 flex-1 px-3 py-2.5 text-[13px]',
          'ex-value min-w-0 px-3 py-2.5 text-[13px]',
        );
        replace(
          '{v.name}\n                      </span>',
          `{v.name}
                        {invalid.includes(v) && <small className="ex-warning">{v.value == null ? '必填' : '待校验'}</small>}
                      </span>`,
        );
        replace(
          /\{v.explanation && \([\s\S]*?\{v.source && \(/,
          `<FieldTrace field={v} locked={locked} active={activeName === v.name}
                          target={scrollTarget?.target} onLocate={onLocate}
                          onChoose={(value,member) => onInlineSave(v,value,member)} />
                      </div>
                      {v.source && (`,
        );
        replace(
          'if (scalar) startInlineEdit(v);',
          'select(v, fieldIndex); if (scalar) startInlineEdit(v);',
        );
        replace(
          'flex items-start gap-1.5',
          'ex-editor flex items-start gap-1.5',
        );
        replace(
          /useEffect\(\(\) => \{\s*if \(!scrollTarget[\s\S]*?\}, \[scrollTarget, view\]\);/,
          'useFieldScroll(scrollTarget, rowRefs);',
        );
        return (
          `import { useFieldScroll, useResultRows } from ${JSON.stringify(hooks)};\n` +
          `import { ResultToolbar, ResultHeader } from ${JSON.stringify(presentation)};\n` +
          `import { Grades, conflictSummary } from ${JSON.stringify(review)};\n` +
          `import { FieldTrace } from ${JSON.stringify(traces)};\n` +
          source
        );
      } else return;
      return source;
    },
  };
}
