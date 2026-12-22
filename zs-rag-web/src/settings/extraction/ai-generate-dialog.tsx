import { Check, Loader2, Plus, RefreshCw, Sparkles } from 'lucide-react';
import {
  useCallback,
  useEffect,
  useRef,
  useState,
  type ChangeEvent,
  type MouseEvent,
} from 'react';
import { Button } from '@/components/ui/button';
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogTitle,
} from '@/components/ui/dialog';
import { useDocumentSuggestions } from './field-suggestions';
import './workspace.css';

export interface AiGenerateDialogProps {
  open: boolean;
  docId: string;
  modelId?: string;
  endpoint: string;
  onOpenChange: (open: boolean) => void;
  onGenerate: (prompt: string) => void;
}

export function AiGenerateDialog({
  open,
  docId,
  modelId,
  endpoint,
  onOpenChange,
  onGenerate,
}: AiGenerateDialogProps) {
  const [prompt, setPrompt] = useState('');
  const [selectedNames, setSelectedNames] = useState<string[]>([]);
  const wasOpenRef = useRef(false);
  const {
    summary,
    suggestions,
    loading: loadingSuggest,
    error: suggestError,
    refresh: handleRefreshSuggestions,
  } = useDocumentSuggestions(docId, endpoint, open, modelId);

  useEffect(() => {
    if (open && !wasOpenRef.current) {
      setPrompt('');
      setSelectedNames([]);
    }
    wasOpenRef.current = open;
  }, [open]);

  useEffect(() => {
    setSelectedNames((prev) =>
      prev.filter((name) => suggestions.some((s) => s.name === name)),
    );
  }, [suggestions]);

  const handleToggleSuggestion = useCallback(
    (event: MouseEvent<HTMLButtonElement>) => {
      const name = event.currentTarget.dataset.name;
      if (!name) return;
      setSelectedNames((prev) =>
        prev.includes(name)
          ? prev.filter((item) => item !== name)
          : [...prev, name],
      );
    },
    [],
  );

  const handleToggleAll = useCallback(() => {
    if (selectedNames.length === suggestions.length) {
      setSelectedNames([]);
    } else {
      setSelectedNames(suggestions.map((s) => s.name));
    }
  }, [selectedNames.length, suggestions]);

  const handlePromptChange = useCallback(
    (event: ChangeEvent<HTMLTextAreaElement>) => {
      setPrompt(event.target.value);
    },
    [],
  );

  const handleCancel = useCallback(() => {
    onOpenChange(false);
  }, [onOpenChange]);

  const handleSubmit = useCallback(() => {
    const picked = suggestions.filter((s) => selectedNames.includes(s.name));
    const trimmed = prompt.trim();
    if (picked.length === 0 && !trimmed) return;
    const sections: string[] = [];
    if (picked.length > 0) {
      sections.push(
        '请结合当前文档结构，为以下关键字段生成抽取 Schema：\n' +
          picked
            .map((s) =>
              s.description ? `- ${s.name}：${s.description}` : `- ${s.name}`,
            )
            .join('\n'),
      );
    }
    if (trimmed) {
      sections.push(picked.length > 0 ? `补充要求：\n${trimmed}` : trimmed);
    }
    onGenerate(sections.join('\n\n'));
    onOpenChange(false);
  }, [suggestions, selectedNames, prompt, onGenerate, onOpenChange]);

  const canSubmit = selectedNames.length > 0 || prompt.trim().length > 0;
  const allSelected =
    suggestions.length > 0 && selectedNames.length === suggestions.length;

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="ex-generate-dialog">
        <div className="ex-generate-header">
          <DialogTitle className="ex-schema-title">AI 生成抽取字段</DialogTitle>
          <span className="ex-generate-hint">基于当前已解析文档智能分析</span>
        </div>
        <DialogDescription className="sr-only">
          根据当前文档内容自动推荐关键字段，支持点选推荐字段或补充自然语言描述后一键生成抽取结构。
        </DialogDescription>

        <section className="ex-suggest-box" aria-label="AI 推荐关键字段">
          <div className="ex-suggest-head">
            <span className="ex-suggest-label">
              <Sparkles size={13} />
              AI 推荐关键字段
            </span>
            <div className="ex-suggest-actions">
              {suggestions.length > 0 && (
                <button
                  type="button"
                  className="ex-suggest-link"
                  onClick={handleToggleAll}
                >
                  {allSelected ? '清空已选' : '全选推荐'}
                </button>
              )}
              <button
                type="button"
                className="ex-suggest-link"
                disabled={loadingSuggest}
                onClick={handleRefreshSuggestions}
                title="重新分析文档并推荐字段"
              >
                <RefreshCw
                  size={12}
                  className={loadingSuggest ? 'ex-progress-spin' : undefined}
                />
                重新推荐
              </button>
            </div>
          </div>

          {loadingSuggest ? (
            <div className="ex-suggest-status" role="status">
              <Loader2 size={13} className="ex-progress-spin" />
              <span>正在分析当前文档内容并推荐关键字段…</span>
            </div>
          ) : suggestions.length > 0 ? (
            <>
              {summary && (
                <p className="ex-suggest-summary" title={summary}>
                  文档概要：{summary}
                </p>
              )}
              <div className="ex-suggest-chips">
                {suggestions.map((item) => {
                  const selected = selectedNames.includes(item.name);
                  return (
                    <button
                      key={item.name}
                      type="button"
                      data-name={item.name}
                      aria-pressed={selected}
                      title={item.description || item.name}
                      onClick={handleToggleSuggestion}
                      className={
                        selected
                          ? 'ex-suggest-chip ex-suggest-chip-active'
                          : 'ex-suggest-chip'
                      }
                    >
                      {selected ? <Check size={12} /> : <Plus size={12} />}
                      <span>{item.name}</span>
                    </button>
                  );
                })}
              </div>
            </>
          ) : (
            <p className="ex-suggest-status">
              {suggestError || '可直接输入自然语言描述需要抽取的字段。'}
            </p>
          )}
        </section>

        <div className="ex-generate-input-group">
          <label
            htmlFor="ex-ai-generate-prompt"
            className="ex-generate-input-label"
          >
            {selectedNames.length > 0
              ? '补充抽取要求（选填）'
              : '描述要抽取的字段（可直接点选上方推荐，或手动输入）'}
          </label>
          <textarea
            id="ex-ai-generate-prompt"
            className="ex-generate-textarea"
            value={prompt}
            onChange={handlePromptChange}
            placeholder={
              suggestions.length > 0
                ? '选填：可补充额外字段或格式要求，例如「预算精确到万元，里程碑拆分为时间与事项两个子字段」。'
                : '例如：提取合同编号、甲方名称、乙方名称、签约日期、合同总金额，以及付款明细（包含阶段名称、应付金额、付款日期）。'
            }
          />
        </div>

        <div className="ex-generate-footer">
          <span className="ex-generate-foot-note">
            {selectedNames.length > 0
              ? `已选 ${selectedNames.length} 个推荐字段，生成后将替换当前字段配置`
              : '生成后将替换当前字段配置'}
          </span>
          <div className="ex-schema-footer">
            <Button
              type="button"
              variant="outline"
              className="ex-schema-btn ex-schema-btn-cancel"
              onClick={handleCancel}
            >
              取消
            </Button>
            <Button
              type="button"
              disabled={!canSubmit}
              className="ex-schema-btn ex-schema-btn-apply"
              onClick={handleSubmit}
            >
              生成字段
            </Button>
          </div>
        </div>
      </DialogContent>
    </Dialog>
  );
}
