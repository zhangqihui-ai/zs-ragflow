import { Check, Loader2, Plus, RefreshCw, Sparkles } from 'lucide-react';
import { useCallback, type ChangeEvent, type MouseEvent } from 'react';
import {
  useDocumentSuggestions,
  type SuggestedField,
} from './field-suggestions';
import './workspace.css';

const MaxPromptLength = 5000;
const DefaultPromptHeader = '请从当前文档中提取以下关键字段：';

function formatSuggestionLine(item: SuggestedField): string {
  return item.description
    ? `- ${item.name}：${item.description}`
    : `- ${item.name}`;
}

function escapeRegExp(text: string): string {
  return text.replace(/[.*+?^${}()|[\]\\]/g, '\\$&');
}

function removeSuggestionLine(prompt: string, name: string): string {
  const linePattern = new RegExp(
    `^\\s*[-•*]\\s*${escapeRegExp(name)}(?:[：:].*)?$`,
  );
  const kept = prompt.split(/\r?\n/).filter((line) => !linePattern.test(line));
  const joined = kept.join('\n').trim();
  if (joined === DefaultPromptHeader) {
    return '';
  }
  return joined;
}

function appendSuggestionsToPrompt(
  prompt: string,
  items: SuggestedField[],
): string {
  if (items.length === 0) return prompt;
  const lines = items.map(formatSuggestionLine).join('\n');
  const trimmed = prompt.trimEnd();
  const next = trimmed
    ? `${trimmed}\n${lines}`
    : `${DefaultPromptHeader}\n${lines}`;
  return next.slice(0, MaxPromptLength);
}

export interface PromptModeEditorProps {
  docId: string;
  modelId?: string;
  endpoint: string;
  value: string;
  controlClassName: string;
  onChange: (value: string) => void;
}

export function PromptModeEditor({
  docId,
  modelId,
  endpoint,
  value,
  controlClassName,
  onChange,
}: PromptModeEditorProps) {
  const { summary, suggestions, loading, error, refresh } =
    useDocumentSuggestions(docId, endpoint, true, modelId);

  const handleTextChange = useCallback(
    (event: ChangeEvent<HTMLTextAreaElement>) => {
      onChange(event.target.value);
    },
    [onChange],
  );

  const handleToggleSuggestion = useCallback(
    (event: MouseEvent<HTMLButtonElement>) => {
      const name = event.currentTarget.dataset.name;
      if (!name) return;
      const item = suggestions.find((s) => s.name === name);
      if (!item) return;
      if (value.includes(item.name)) {
        const removed = removeSuggestionLine(value, item.name);
        if (removed !== value.trim()) {
          onChange(removed);
        }
        return;
      }
      onChange(appendSuggestionsToPrompt(value, [item]));
    },
    [suggestions, value, onChange],
  );

  const missingSuggestions = suggestions.filter(
    (item) => !value.includes(item.name),
  );

  const handleInsertAll = useCallback(() => {
    if (missingSuggestions.length === 0) return;
    onChange(appendSuggestionsToPrompt(value, missingSuggestions));
  }, [missingSuggestions, value, onChange]);

  return (
    <div className="ex-prompt-wrap">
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
                disabled={missingSuggestions.length === 0}
                onClick={handleInsertAll}
              >
                {missingSuggestions.length === 0
                  ? '已全部填入'
                  : '一键填入全部'}
              </button>
            )}
            <button
              type="button"
              className="ex-suggest-link"
              disabled={loading}
              onClick={refresh}
              title="重新分析文档并推荐字段"
            >
              <RefreshCw
                size={12}
                className={loading ? 'ex-progress-spin' : undefined}
              />
              重新推荐
            </button>
          </div>
        </div>

        {loading ? (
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
                const inserted = value.includes(item.name);
                return (
                  <button
                    key={item.name}
                    type="button"
                    data-name={item.name}
                    aria-pressed={inserted}
                    title={item.description || item.name}
                    onClick={handleToggleSuggestion}
                    className={
                      inserted
                        ? 'ex-suggest-chip ex-suggest-chip-active'
                        : 'ex-suggest-chip'
                    }
                  >
                    {inserted ? <Check size={12} /> : <Plus size={12} />}
                    <span>{item.name}</span>
                  </button>
                );
              })}
            </div>
          </>
        ) : (
          <p className="ex-suggest-status">
            {error || '点选推荐字段可快速填入下方抽取要求。'}
          </p>
        )}
      </section>

      <textarea
        className={controlClassName + ' h-60 w-full py-2.5 text-sm leading-6'}
        maxLength={MaxPromptLength}
        placeholder="描述要从当前文档提取的字段和格式要求，或直接点选上方 AI 推荐字段，结果将以 JSON 返回。"
        value={value}
        onChange={handleTextChange}
      />
      <p className="ex-prompt-count">
        {value.length} / {MaxPromptLength}
      </p>
    </div>
  );
}
