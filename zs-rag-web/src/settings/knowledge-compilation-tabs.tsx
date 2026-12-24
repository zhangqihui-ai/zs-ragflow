import { Route, Shapes } from 'lucide-react';
import { useSearchParams } from 'react-router';
import { compilerCategory, pipelineCategory } from '../library-routes';

type KnowledgeCompilationCategory = typeof pipelineCategory | typeof compilerCategory;

const tabs: ReadonlyArray<{
  value: KnowledgeCompilationCategory;
  label: string;
  icon: typeof Route;
}> = [
  { value: pipelineCategory, label: '数据管道', icon: Route },
  { value: compilerCategory, label: '编译算子', icon: Shapes },
];

export function KnowledgeCompilationTabs({
  activeCategory,
}: {
  activeCategory: KnowledgeCompilationCategory;
}) {
  const [searchParams, setSearchParams] = useSearchParams();

  function selectTab(nextCategory: KnowledgeCompilationCategory) {
    if (nextCategory === activeCategory) return;
    const next = new URLSearchParams(searchParams);
    next.set('canvas_category', nextCategory);
    next.set('view', 'standalone');
    next.set('page', '1');
    next.delete('operator_kind');
    next.delete('pipeline_owner');
    setSearchParams(next, { replace: true });
  }

  return (
    <div className="knowledge-compilation-tabs" role="tablist" aria-label="知识编译分类">
      {tabs.map(({ value, label, icon: Icon }) => {
        const selected = activeCategory === value;
        return (
          <button
            key={value}
            type="button"
            role="tab"
            aria-selected={selected}
            className="knowledge-compilation-tab"
            onClick={() => selectTab(value)}
          >
            <Icon size={16} aria-hidden="true" />
            <span>{label}</span>
          </button>
        );
      })}
    </div>
  );
}
