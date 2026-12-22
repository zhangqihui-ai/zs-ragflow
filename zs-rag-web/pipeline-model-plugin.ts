import { resolve } from 'node:path';
import type { Plugin } from 'vite';

// Extend only pipeline fields in the shared editor (including the dataset tabs).
// Context also reaches the Extractor's portalled model settings.
export function pipelineModels(root: string, original: string): Plugin {
  const shared = resolve(original, 'src') + '/';
  const module = JSON.stringify(resolve(root, 'src/pipeline-model.tsx'));
  return {
    name: 'pipeline-default-model',
    enforce: 'pre',
    transform(source, id) {
      if (!id.startsWith(shared)) return;
      const file = id.slice(shared.length);
      const extend = (names: string, ...edits: [string, string][]) => {
        for (const [from, to] of edits) {
          if (!source.includes(from))
            throw new Error(
              'Pipeline model field changed in ' + file + ': ' + from,
            );
          source = source.replace(from, to);
        }
        return 'import { ' + names + ' } from ' + module + ';\n' + source;
      };
      switch (file) {
        case 'pages/agents/create-agent-form.tsx':
          return extend(
            'PipelineModelScope, pipelineDefault',
            ["import { useCallback } from 'react';", "import { Fragment, useCallback } from 'react';"],
            [
              'const form = useForm<FormSchemaType>({',
              `const isPipeline = selectedType === FlowType.Flow;
  const ModelScope = isPipeline ? PipelineModelScope : Fragment;
  const form = useForm<FormSchemaType>({`,
            ],
            [
              "defaultValues: { name: '', type: selectedType },",
              "defaultValues: { name: '', type: selectedType, ...(isPipeline && modelBindings?.modelCount ? { llm_id: pipelineDefault } : {}) },",
            ],
            [
              '<ModelTreeSelectFormField',
              '<ModelScope><ModelTreeSelectFormField',
            ],
            [
              'modelTypes={modelBindings?.modelTypes}\n            required\n          />',
              'modelTypes={modelBindings?.modelTypes} required /></ModelScope>',
            ],
          );
        case 'pages/agents/template-retrieval-binding.ts':
          // Bind both the graph form and executable parameters of empty nodes.
          return source.replace('  Operator.Extractor,', '  Operator.Extractor,\n  Operator.Compiler,');
        case 'pages/agent/form/extractor-form/index.tsx':
        case 'pages/agent/form/compilation-form/index.tsx': {
          const field = file.includes('extractor-form')
            ? 'LargeModelFormField'
            : 'LlmSettingFieldItems';
          if (field === 'LlmSettingFieldItems') {
            source = source.replace(
              'groupFormSchema,\n    { ownerTenantId }',
              'groupFormSchema,\n    { ownerTenantId, allowPipelineDefault: true }',
            );
          }
          return extend(
            'PipelineModelScope',
            [
              '<' + field,
              '<PipelineModelScope ownerTenantId={ownerTenantId}><' + field,
            ],
            ['</' + field + '>', '</' + field + '></PipelineModelScope>'],
          );
        }
        case 'pages/agent/form/parser-form/audio-form-fields.tsx':
        case 'pages/agent/form/parser-form/vision-form-fields.tsx':
          if (file.includes('vision-form')) {
            source = source.replace(
              'defaultModelDictionary[ModelTypeToField.vision]',
              'pipelineDefault',
            );
          }
          return extend(
            'PipelineModelScope, pipelineDefault',
            [
              '<ModelTreeSelectFormField',
              '<PipelineModelScope kind="' +
                (file.includes('vision-form') ? 'vision' : 'asr') +
                '" ownerTenantId={ownerTenantId}><ModelTreeSelectFormField',
            ],
            [
              'ownerTenantId={ownerTenantId}\n' +
                (file.includes('vision-form') ? '        ' : '      ') +
                '/>',
              'ownerTenantId={ownerTenantId} /></PipelineModelScope>',
            ],
          );
        case 'components/model-tree-select.tsx':
          return extend(
            'usePipelineOptions, pipelineDefault',
            [
              'treeData,\n    isFetched: modelsFetched',
              'treeData: models,\n    isFetched: modelsFetched',
            ],
            [
              'const legacyIdMap =',
              'const treeData = usePipelineOptions<TreeSelectNode>(models);\n  const legacyIdMap =',
            ],
            [
              'if (!node?.data) return null;',
              'if (node?.id === pipelineDefault) return node.label;\n      if (!node?.data) return null;',
            ],
          );
        case 'components/llm-select/next.tsx':
          return extend('pipelineDefault, DefaultModelLabel', [
            '{isModelMissing ? (',
            '{value === pipelineDefault ? <DefaultModelLabel ownerTenantId={ownerTenantId} /> : isModelMissing ? (',
          ]);
        case 'pages/agent/canvas/node/card.tsx':
          return extend('pipelineDefault, DefaultModelLabel', [
            'const isUnavailable = !!llmId',
            'if (llmId === pipelineDefault) return <LabelCard><DefaultModelLabel ownerTenantId={ownerTenantId} /></LabelCard>;\n  const isUnavailable = !!llmId',
          ]);
        case 'pages/agent/utils/canvas-checklist.ts':
          return extend('pipelineDefault', [
            '!validModelIds.has(form?.model_id ?? form?.llm_id)',
            '!((label === Operator.Compiler || label === Operator.Extractor) && (form?.model_id ?? form?.llm_id) === pipelineDefault) && !validModelIds.has(form?.model_id ?? form?.llm_id)',
          ]);
        case 'hooks/use-unavailable-value-validation.ts':
          return extend(
            'pipelineDefault',
            [
              'modelTypes = ModelTypeMap.llm_id,',
              'modelTypes = ModelTypeMap.llm_id, allowPipelineDefault = false,',
            ],
            [
              'modelTypes?: string[];',
              'modelTypes?: string[]; allowPipelineDefault?: boolean;',
            ],
            [
              'const { validIds, isFetched: modelsFetched }',
              'const { validIds: modelIds, isFetched: modelsFetched }',
            ],
            [
              'const { formSchema } = useUnavailableValueFormSchema(schema, {',
              'const validIds = useMemo(() => allowPipelineDefault ? new Set([...modelIds, pipelineDefault]) : modelIds, [allowPipelineDefault, modelIds]);\n  const { formSchema } = useUnavailableValueFormSchema(schema, {',
            ],
          );
        case 'pages/agent/hooks/use-add-node.ts':
          return extend(
            'pipelineDefault',
            [
              '...getInitialExtractorValues(),\n        llm_id: llmId',
              '...getInitialExtractorValues(),\n        llm_id: pipelineDefault',
            ],
            [
              '...initialCompilationValues, llm_id: llmId',
              '...initialCompilationValues, llm_id: pipelineDefault',
            ],
          );
        case 'pages/agent/form/parser-form/utils.ts':
          return extend(
            'pipelineDefault',
            [
              "field ? defaultModelDictionary[field] : ''",
              "field ? pipelineDefault : ''",
            ],
            [
              "defaultModelDictionary[ModelTypeToField.vision] ?? ''",
              'pipelineDefault',
            ],
          );
      }
    },
  };
}
