import { useSearchParams } from 'react-router';
import { useFetchUserInfo } from '@/hooks/use-user-setting-request';
import { standaloneAgentCategory } from '../library-routes';

export function isStandalonePipeline(search: URLSearchParams) {
  return standaloneAgentCategory(search.toString()) === 'dataflow_canvas';
}

export function pipelineOwner(search: URLSearchParams) {
  return isStandalonePipeline(search) ? search.get('pipeline_owner') : null;
}

export function PipelineOwnerFilter() {
  return <OwnerFilter param="pipeline_owner" labelSuffix="可修改的数据管道" />;
}

export function SearchOwnerFilter() {
  return <OwnerFilter param="search_owner" labelSuffix="创建的搜索" />;
}

function useOwnerLabel(labelSuffix: string) {
  const { data: { id, nickname, email } } = useFetchUserInfo();
  const name = nickname || email;
  return { id, label: id && name ? `${name} ${labelSuffix}` : '' };
}

export function CompilationOwnerHeading() {
  const { label } = useOwnerLabel('可修改的编译算子');
  if (!label) return null;
  return (
    <div className="compilation-filter workspace-owner-filter">
      <h2 className="compilation-owner-label" title={label}>{label}</h2>
    </div>
  );
}

function OwnerFilter({ param, labelSuffix }: { param: string; labelSuffix: string }) {
  const [search, setSearch] = useSearchParams();
  const { id, label } = useOwnerLabel(labelSuffix);
  if (!id || !label) return null;
  const selected = search.get(param) === id;
  return (
    <div className="compilation-filter workspace-owner-filter">
      <button type="button" title={label} aria-pressed={selected} onClick={() => {
        const next = new URLSearchParams(search);
        if (selected) next.delete(param);
        else next.set(param, id);
        next.set('page', '1');
        setSearch(next);
      }}>
        {label}
      </button>
    </div>
  );
}
