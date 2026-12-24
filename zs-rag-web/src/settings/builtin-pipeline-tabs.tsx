import { useState } from 'react';

export function usePipelineTab<T extends { id: string }>(items: T[]) {
  const [preferCompiler, setCompiler] = useState(false);
  const parsers = items.filter((item) => !item.id.startsWith('compile_'));
  const compilers = items.filter((item) => item.id.startsWith('compile_'));
  // A search matching only one category opens that category automatically.
  const compiler = compilers.length > 0 && (preferCompiler || !parsers.length);
  return {
    compiler,
    setCompiler,
    items: compiler ? compilers : parsers,
    hasParsers: parsers.length > 0,
    hasCompilers: compilers.length > 0,
  };
}

export function BuiltinPipelineTabs({
  parserLabel, compiler, setCompiler, hasParsers, hasCompilers,
}: ReturnType<typeof usePipelineTab> & { parserLabel: string }) {
  function showParsers() { setCompiler(false); }
  function showCompilers() { setCompiler(true); }

  return (
    <div className="compilation-filter mb-3" role="group" aria-label="内置流程分类">
      <button type="button" aria-pressed={!compiler} disabled={!hasParsers} onClick={showParsers}>
        {parserLabel}
      </button>
      <button type="button" aria-pressed={compiler} disabled={!hasCompilers} onClick={showCompilers}>
        内置数据管道
      </button>
    </div>
  );
}
