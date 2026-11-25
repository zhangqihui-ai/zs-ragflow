import { CompilationTemplateGroupEditor } from '@/components/compilation-template-group';
import { Button } from '@/components/ui/button';
import { useMutation, useQueryClient } from '@tanstack/react-query';
import { useState } from 'react';
import { useNavigate, useParams } from 'react-router';
import type { ICompilationTemplateConfigRequest } from '../../../web/src/interfaces/request/compilation-template';
import { compilationOperatorsHref } from '../library-routes';
import {
  BuiltinDefaultsKey,
  updateBuiltinCompilationDefault,
  useBuiltinCompilationDefaults,
} from './builtin-compilation-defaults';
import { CompilationKinds } from './compilation-filter';

type DefaultValues = { description?: string; config: ICompilationTemplateConfigRequest };

export default function BuiltinCompilationEditor() {
  const { templateId = '' } = useParams();
  const navigate = useNavigate();
  const queryClient = useQueryClient();
  const [restoreVersion, setRestoreVersion] = useState(0);
  const catalog = useBuiltinCompilationDefaults();
  const template = catalog.data?.templates.find((item) => item.id === templateId);
  const name = CompilationKinds.find(([kind]) => kind === template?.kind)?.[1];
  const mutation = useMutation({
    mutationFn: (values: DefaultValues | undefined) => updateBuiltinCompilationDefault(templateId,
      values
        ? { method: 'PUT', body: JSON.stringify({ description: values.description ?? '', config: values.config }) }
        : { method: 'DELETE' },
    ),
    onSuccess: async (_, values) => {
      await queryClient.invalidateQueries({ queryKey: BuiltinDefaultsKey });
      if (values) goBack();
      else setRestoreVersion((version) => version + 1);
    },
  });

  function goBack() {
    navigate(compilationOperatorsHref);
  }

  function save(values: DefaultValues) {
    if (!catalog.data?.editable || mutation.isPending) return;
    mutation.mutate(values);
  }

  function restore() {
    if (!catalog.data?.editable || mutation.isPending) return;
    if (window.confirm('恢复系统默认后，下次选用或复制此模板将使用系统预设。确定恢复？')) {
      mutation.mutate(undefined);
    }
  }

  if (!catalog.data && !catalog.isError) return null;

  return (
    <section className="h-full min-h-0 flex flex-col bg-bg-base">
      {mutation.error && <p role="alert" className="px-5 py-2 text-sm">{mutation.error.message}</p>}
      {template && name ? (
        <CompilationTemplateGroupEditor
          key={templateId + ':' + restoreVersion}
          onSuccess={goBack}
          onCancel={goBack}
          cancelText="返回"
          builtinDefault={{
            template,
            name,
            editable: Boolean(catalog.data?.editable),
            pending: mutation.isPending,
            save,
            restore,
          }}
        />
      ) : (
        <div className="px-5 py-4">
          <p role="alert" className="mb-3">
            {catalog.error?.message ?? '找不到此内置编译算子模板。'}
          </p>
          <Button type="button" variant="outline" onClick={goBack}>返回</Button>
        </div>
      )}
    </section>
  );
}
