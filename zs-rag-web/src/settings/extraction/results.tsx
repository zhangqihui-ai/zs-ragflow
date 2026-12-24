import { Download } from 'lucide-react';
import { type ChangeEvent, type MouseEvent } from 'react';
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu';
import { Filters, type Filter, type useResultRows } from './use-result-rows';
import './workspace.css';

type ToolbarProps = {
  state: ReturnType<typeof useResultRows>;
  model: string;
  copyJson: () => void;
  downloadJson: () => void;
  exportExcel: () => void;
};

export function ResultToolbar({
  state,
  model,
  copyJson,
  downloadJson,
  exportExcel,
}: ToolbarProps) {
  const { view, counts, filter, hide, extracted, invalidCount } = state;
  const isTable = view === '字段详情';
  function selectFilter(event: MouseEvent<HTMLButtonElement>) {
    state.setFilter(event.currentTarget.value as Filter);
    state.setView('字段详情');
  }
  function toggleHidden(event: ChangeEvent<HTMLInputElement>) {
    state.setHide(event.target.checked);
  }
  function showPending() {
    state.setFilter('待补全');
    state.setView('字段详情');
  }
  function showJson() {
    state.setView('JSON');
  }
  function showEvidence() {
    state.setView('字段与证据');
  }
  return (
    <div className="ex-summary">
      <div className="ex-line">
        <span>
          已提取 <strong>{extracted}</strong> / {counts.全部}
        </span>
        <progress
          value={extracted}
          max={counts.全部 || 1}
          aria-label="已提取字段比例"
        />
        {invalidCount > 0 && (
          <button
            type="button"
            className="ex-warning"
            onClick={showPending}
            title="请补全必填字段或检查类型"
          >
            待校验 {invalidCount}
          </button>
        )}
        <span className="ex-model" title={model}>
          {model}
        </span>
        <DropdownMenu>
          <DropdownMenuTrigger className="ex-export">
            <Download size={14} /> 导出
          </DropdownMenuTrigger>
          <DropdownMenuContent align="end">
            <DropdownMenuItem onSelect={exportExcel}>
              导出 Excel
            </DropdownMenuItem>
            <DropdownMenuItem onSelect={copyJson}>
              复制{view === '字段与证据' ? '完整证据' : ''} JSON
            </DropdownMenuItem>
            <DropdownMenuItem onSelect={downloadJson}>
              下载{view === '字段与证据' ? '完整证据' : ''} JSON
            </DropdownMenuItem>
          </DropdownMenuContent>
        </DropdownMenu>
      </div>
      <div className="ex-filters ex-main-filters">
        {Filters.map((name) => (
          <button
            key={name}
            type="button"
            value={name}
            onClick={selectFilter}
            aria-pressed={isTable && filter === name}
          >
            {name} <span>{counts[name]}</span>
          </button>
        ))}
        {isTable && filter !== '待补全' && filter !== '冲突' && (
          <label>
            <input type="checkbox" checked={hide} onChange={toggleHidden} />
            隐藏空值
          </label>
        )}
        <button type="button" onClick={showJson} aria-pressed={!isTable}>
          JSON
        </button>
      </div>
      {!isTable && (
        <div className="ex-filters">
          <button
            type="button"
            onClick={showJson}
            aria-pressed={view === 'JSON'}
          >
            仅字段值
          </button>
          <button
            type="button"
            onClick={showEvidence}
            aria-pressed={view === '字段与证据'}
          >
            字段与证据
          </button>
        </div>
      )}
    </div>
  );
}

export function ResultHeader({ locked }: { locked: boolean }) {
  return (
    <div className="ex-heading">
      <span>字段名称</span>
      <span>抽取结果</span>
      <span>原文</span>
      {!locked && <span>编辑</span>}
    </div>
  );
}
