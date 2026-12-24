import { Check, ChevronDown, Layers } from "lucide-react";
import { useState, type MouseEvent, type ReactNode } from "react";
import type { EmbeddingOption } from "./datasets-api";
import { PickerSearch } from "./picker-search";
import { useDialogDropdown } from "./settings/use-dialog-dropdown";

export function EmbeddingPicker({
  options,
  value,
  onChange,
  disabled,
  embedded,
  testId,
  fallback,
}: {
  options: EmbeddingOption[];
  value: string;
  onChange: (id: string) => void;
  disabled: boolean;
  embedded?: boolean;
  testId?: string;
  fallback?: ReactNode;
}) {
  const { id, trigger, panel, close } = useDialogDropdown(320);
  const [query, setQuery] = useState("");
  const selected = options.find((item) => item.id === value);
  const search = query.trim().toLowerCase();
  const groups = new Map<string, EmbeddingOption[]>();
  for (const item of options) {
    if (!item.label.toLowerCase().includes(search) && !item.provider.toLowerCase().includes(search))
      continue;
    const group = groups.get(item.provider);
    if (group) group.push(item);
    else groups.set(item.provider, [item]);
  }
  function reset() {
    setQuery("");
  }
  function choose(event: MouseEvent<HTMLButtonElement>) {
    onChange(event.currentTarget.value);
    close();
  }
  return (
    <div className="role-field">
      {!embedded && (
        <>
          {" "}
          <label htmlFor={id}>Embedding 模型</label>
          <input type="hidden" name="model" value={value} />
        </>
      )}
      <button
        type="button"
        className="form-field"
        ref={trigger}
        id={id}
        data-testid={testId}
        aria-label={embedded ? "Embedding 模型" : undefined}
        title={selected?.label}
        onClick={reset}
        disabled={disabled || !options.length}
      >
        <Layers size={16} aria-hidden="true" />
        <span className="dataset-truncate">
          {selected?.label || fallback || "请选择 Embedding 模型"}
        </span>
        <ChevronDown size={14} aria-hidden="true" />
      </button>
      <div
        ref={panel}
        className="dataset-picker-options embedding-options"
        role="group"
        aria-label="Embedding 模型选择"
      >
        <PickerSearch placeholder="搜索模型、实例或供应商" value={query} onChange={setQuery} />
        <div className="embedding-results">
          {Array.from(groups, ([provider, items]) => (
            <div key={provider} role="group" aria-label={provider}>
              <div className="embedding-provider dataset-truncate" title={provider}>
                {provider}
              </div>
              {items.map((item) => (
                <button
                  type="button"
                  key={item.id}
                  value={item.id}
                  title={item.label}
                  aria-pressed={item.id === value}
                  onClick={choose}
                >
                  <span className="dataset-truncate">{item.name}</span>
                  {item.instance && item.instance !== provider && (
                    <small className="dataset-truncate">{item.instance}</small>
                  )}
                  {item.id === value && <Check size={14} aria-hidden="true" />}
                </button>
              ))}
            </div>
          ))}
          {!groups.size && <p>没有匹配的 Embedding 模型</p>}
        </div>
      </div>
    </div>
  );
}
