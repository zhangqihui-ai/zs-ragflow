'use client';

import { Button } from '@/components/ui/button';
import {
  FormControl,
  FormField,
  FormItem,
  FormLabel,
  FormMessage,
} from '@/components/ui/form';
import { Skeleton } from '@/components/ui/skeleton';
import { Textarea } from '@/components/ui/textarea';
import type { IAgenticRagSettings } from '@/interfaces/database/chat';
import { cn } from '@/lib/utils';
import { getDirAttribute } from '@/utils/text-direction';
import { useEffect } from 'react';
import { useFormContext, useWatch } from 'react-hook-form';
import { useTranslation } from 'react-i18next';

interface AgenticTemplateFormFieldProps {
  name: string;
  config?: Pick<IAgenticRagSettings, 'override'> & {
    defaults: Pick<IAgenticRagSettings['defaults'], 'content'>;
  };
  tools?: IAgenticRagSettings['available_tools'];
  loadingTools?: boolean;
}

const WebSearchTool: IAgenticRagSettings['available_tools'][number] = {
  name: 'web_search',
  description:
    'Searches public web sources and returns snippets and links when web search is enabled for the turn.',
};

export function AgenticTemplateFormField({
  name,
  config,
  tools,
  loadingTools,
}: AgenticTemplateFormFieldProps) {
  const { t } = useTranslation();
  const { control, setValue } = useFormContext();

  const value = useWatch({ control, name });
  const defaultContent = config?.defaults.content;
  // Web search is injected per turn and is not part of the template registry.
  const catalog = tools?.some(({ name }) => name === WebSearchTool.name)
    ? tools
    : tools && [...tools, WebSearchTool];

  // The template arrives after the form's own reset; fill it only while the
  // field has no value. An empty string is an explicit edit, and the submit
  // path maps it back to the shipped template.
  useEffect(() => {
    if (!config || value != null) return;
    setValue(name, config.override?.content ?? config.defaults.content);
  }, [config, value, name, setValue]);

  const handleReset = () => {
    if (defaultContent === undefined) return;
    setValue(name, defaultContent, { shouldDirty: true, shouldValidate: true });
  };

  return (
    <>
      <FormField
        control={control}
        name={name}
        render={({ field }) => (
          <FormItem>
            <div className="flex items-center justify-between">
              <FormLabel tooltip={t('chat.agenticTemplateTip')}>
                {t('chat.agenticTemplate')}
              </FormLabel>
              <Button
                type="button"
                variant="outline"
                size="sm"
                onClick={handleReset}
                disabled={
                  defaultContent === undefined || value === defaultContent
                }
              >
                {t('chat.resetToDefault')}
              </Button>
            </div>
            <FormControl>
              <Textarea
                {...field}
                value={field.value ?? ''}
                rows={10}
                className="overflow-y-auto"
                dir={getDirAttribute(value || '')}
              />
            </FormControl>
            <FormMessage />
          </FormItem>
        )}
      />
      {(catalog || loadingTools) && (
        <section className="min-w-0 space-y-2" aria-busy={loadingTools}>
          <h3 className="text-sm font-medium">
            {t('chat.agenticAvailableTools')}
          </h3>
          {catalog ? (
            <dl className="divide-y divide-border-button rounded-md border border-border-button bg-bg-input px-3">
              {catalog.map(({ name, description, compiled_artifact }) => (
                <div
                  key={name}
                  className={cn(
                    'space-y-1 py-2',
                    compiled_artifact && 'bg-accent-primary/10',
                  )}
                >
                  <dt
                    className={cn(
                      'break-all font-mono text-xs',
                      compiled_artifact
                        ? 'font-semibold text-accent-primary'
                        : 'text-text-primary',
                    )}
                  >
                    {name}
                  </dt>
                  <dd className="break-words text-xs leading-relaxed text-text-secondary">
                    {t('chat.agenticToolDescriptions.' + name, {
                      defaultValue: description.trim().split(/\n\s*\n/, 1)[0],
                    })}
                  </dd>
                </div>
              ))}
            </dl>
          ) : (
            <Skeleton className="h-12" />
          )}
        </section>
      )}
    </>
  );
}
