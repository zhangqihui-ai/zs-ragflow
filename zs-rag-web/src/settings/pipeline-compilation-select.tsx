import { SelectWithSearch, type SelectWithSearchFlagProps } from '@/components/originui/select-with-search';
import { AgentKeys } from '@/hooks/use-agent-request';
import { CompilationTemplateGroupKeys } from '@/hooks/use-compilation-template-group-request';
import { useFetchTenantInfo } from '@/hooks/use-user-setting-request';
import { useQueryClient } from '@tanstack/react-query';
import { useEffect, useRef, useState } from 'react';
import { useParams } from 'react-router';
import { api, readSession } from '../session';
import { useBuiltinCompilationDefaults } from './builtin-compilation-defaults';
import { CompilationKinds } from './compilation-filter';

const BuiltinPrefix = 'builtin:';

export function PipelineCompilationSelect({ ownerTenantId, options = [], loading, onChange, ...props }: Omit<SelectWithSearchFlagProps, 'options'> & {
  ownerTenantId?: string;
  options?: { label: string; value: string }[];
}) {
  const { id: pipelineId } = useParams();
  const { data: tenant } = useFetchTenantInfo();
  const canCopy = Boolean(pipelineId) && (!ownerTenantId || ownerTenantId === tenant.tenant_id);
  const { data: catalog, isLoading: catalogLoading, error: catalogError } = useBuiltinCompilationDefaults();
  const templates = catalog?.templates ?? [];
  const queryClient = useQueryClient();
  const mounted = useRef(false);
  const pending = useRef(false);
  const [copying, setCopying] = useState(false);
  const [error, setError] = useState('');
  const [resetCount, setResetCount] = useState(0);

  useEffect(() => {
    mounted.current = true;
    return () => { mounted.current = false; };
  }, []);

  const builtins = canCopy && !loading ? CompilationKinds.flatMap(([kind, label]) =>
    templates.some((template) => template.kind === kind)
      ? [{ label, value: BuiltinPrefix + kind }]
      : [],
  ) : [];
  const userOptions = options.filter((item) => !item.value.startsWith(BuiltinPrefix));
  const choices = builtins.length ? [
    { label: '用户创建的编译算子', options: userOptions },
    { label: '内置编译算子模板', options: builtins },
  ].filter((group) => group.options.length) : options.filter(
    (item) => !item.value.startsWith(BuiltinPrefix) || item.value === props.value,
  );

  async function select(value: string) {
    if (pending.current) return;
    setError('');
    if (!value.startsWith(BuiltinPrefix)) {
      onChange?.(value);
      return;
    }
    if (!canCopy) return;
    const kind = value.slice(BuiltinPrefix.length);
    const template = templates.find((item) => item.kind === kind);
    if (!template) return;

    pending.current = true;
    setCopying(true);
    try {
      const group = await api<{ id: string }>('/api/v1/compilation-template-groups/from-pipeline', {
        method: 'POST',
        body: JSON.stringify({ pipeline_id: pipelineId, template_id: template.id }),
      }, readSession());
      if (!group?.id) throw new Error('无法绑定内置编译算子，请重试。');
      await queryClient.invalidateQueries({ queryKey: CompilationTemplateGroupKeys.all() });
      void queryClient.invalidateQueries({ queryKey: AgentKeys.list() });
      if (mounted.current) onChange?.(group.id);
    } catch (reason) {
      if (mounted.current) {
        setError(reason instanceof Error ? reason.message : '无法绑定内置编译算子，请重试。');
        setResetCount((count) => count + 1);
      }
    } finally {
      pending.current = false;
      if (mounted.current) setCopying(false);
    }
  }

  return (
    <>
      <SelectWithSearch key={resetCount} {...props} options={choices} loading={loading || catalogLoading || copying}
        disabled={props.disabled || copying} onChange={select} testId="pipeline-compilation-select" />
      {(error || (canCopy && catalogError)) && <p className="text-sm text-text-secondary" role="alert">{error || catalogError?.message}</p>}
    </>
  );
}
