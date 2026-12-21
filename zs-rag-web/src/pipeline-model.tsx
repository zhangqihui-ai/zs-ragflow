import { useFetchDefaultModels } from '@/hooks/use-llm-request';
import { useFetchTenantInfo } from '@/hooks/use-user-setting-request';
import {
  createContext,
  useContext,
  useMemo,
  type PropsWithChildren,
} from 'react';

// Serialized in pipeline DSL. Empty values can inherit a fixed dataset model.
export const pipelineDefault = '__default__';
const defaultLabel = '使用默认模型';
const LabelContext = createContext('');

type ModelScope = {
  kind?: 'chat' | 'vision' | 'asr';
  ownerTenantId?: string;
};

function useDefaultLabel({ kind = 'chat', ownerTenantId }: ModelScope) {
  const { data: tenant } = useFetchTenantInfo();
  const { data, loading } = useFetchDefaultModels();
  // The defaults endpoint only describes the active workspace.
  if (ownerTenantId && ownerTenantId !== tenant.tenant_id) return defaultLabel;
  const model = data.find((item) => item.model_type === kind);
  if (!model && loading) return defaultLabel;
  const name = model?.model_name?.trim();
  const detail = name ? (model?.enable ? name : name + '，不可用') : '未配置';
  return defaultLabel + '（' + detail + '）';
}

export function DefaultModelLabel(props: ModelScope) {
  const label = useDefaultLabel(props);
  return (
    <span className="block min-w-0 truncate" title={label}>
      {label}
    </span>
  );
}

export function PipelineModelScope({
  children,
  ...props
}: PropsWithChildren<ModelScope>) {
  const label = useDefaultLabel(props);
  return (
    <LabelContext.Provider value={label}>{children}</LabelContext.Provider>
  );
}

export function usePipelineOptions<T>(models: T[]) {
  const title = useContext(LabelContext);
  return useMemo(
    () =>
      title
        ? [
            {
              id: pipelineDefault,
              title,
              label: (
                <span className="truncate" title={title}>
                  {title}
                </span>
              ),
            },
            ...models,
          ]
        : models,
    [title, models],
  );
}
