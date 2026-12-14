'use client';

import { AvatarNameDescription } from '@/components/avatar-name-description';
import { KnowledgeBaseFormField } from '@/components/knowledge-base-item';
import { LlmSettingFieldItems } from '@/components/llm-setting-items/next';
import { Button } from '@/components/ui/button';
import message from '@/components/ui/message';
import {
  FormControl,
  FormField,
  FormItem,
  FormLabel,
  FormMessage,
} from '@/components/ui/form';
import { Textarea } from '@/components/ui/textarea';
import { useGenerateChatDescription } from '@/hooks/use-chat-request';
import { prefixName } from '@/utils/form';
import { getDirAttribute } from '@/utils/text-direction';
import { isEqual } from 'lodash';
import { LoaderCircle, Sparkles } from 'lucide-react';
import { useFormContext, useWatch } from 'react-hook-form';
import { useTranslation } from 'react-i18next';
import { useParams } from 'react-router';

interface ChatBasicSettingProps {
  prefix?: string;
  option?: Record<string, any>;
  hideName?: boolean;
  collapseOpen?: boolean;
  onCollapseOpenChange?: (open: boolean) => void;
  chatTenantId: string;
  teamChat: boolean;
}

export default function ChatBasicSetting({
  prefix = '',
  hideName = false,
  collapseOpen,
  onCollapseOpenChange,
  chatTenantId,
  teamChat,
}: ChatBasicSettingProps) {
  const { t, i18n } = useTranslation();
  const { id: chatId } = useParams();
  const form = useFormContext();
  const { mutate: generateDescription, isPending } =
    useGenerateChatDescription(chatId);
  const datasetField = prefixName(prefix, 'dataset_ids');
  const nameField = prefixName(prefix, 'name');
  const descriptionField = prefixName(prefix, 'description');
  const datasetIds = useWatch({ control: form.control, name: datasetField });

  const prologueValue = useWatch({
    control: form.control,
    name: prefixName(prefix, 'prompt_config.prologue'),
  });

  const llmSettingPrefix = prefixName(prefix, 'llm_setting');

  function handleGenerateDescription() {
    if (!chatId || isPending || !datasetIds?.length) return;
    const selectedDatasets = [...datasetIds];
    const name = form.getValues(nameField) ?? '';
    const previousDescription = form.getValues(descriptionField);
    generateDescription(
      {
        name,
        dataset_ids: selectedDatasets,
        language: i18n.resolvedLanguage,
      },
      {
        onSuccess(description) {
          if (description === undefined) return;
          if (
            !isEqual(selectedDatasets, form.getValues(datasetField)) ||
            name !== (form.getValues(nameField) ?? '') ||
            previousDescription !== form.getValues(descriptionField)
          ) {
            message.info(t('chat.generateDescriptionDraftChanged'));
            return;
          }
          form.setValue(descriptionField, description, {
            shouldDirty: true,
            shouldValidate: true,
          });
        },
      },
    );
  }

  return (
    <div className="space-y-8">
      {hideName || (
        <AvatarNameDescription
          avatarField={prefixName(prefix, 'icon')}
          nameField={nameField}
          descriptionField={descriptionField}
          descriptionAction={
            chatId && (
              <span
                title={
                  datasetIds?.length
                    ? undefined
                    : t('chat.generateDescriptionChooseDatasets')
                }
              >
                <Button
                  type="button"
                  variant="ghost"
                  size="sm"
                  className="mt-1 text-nav-active-text hover:text-nav-active-text"
                  disabled={isPending || !datasetIds?.length}
                  onClick={handleGenerateDescription}
                >
                  {isPending ? (
                    <LoaderCircle className="animate-spin" aria-hidden="true" />
                  ) : (
                    <Sparkles aria-hidden="true" />
                  )}
                  {t(
                    isPending
                      ? 'chat.generatingDescription'
                      : 'chat.generateChatDescription',
                  )}
                </Button>
              </span>
            )
          }
        />
      )}
      <LlmSettingFieldItems
        prefix={llmSettingPrefix}
        llmId={prefixName(prefix, 'llm_id')}
        showCollapse
        collapseOpen={collapseOpen}
        onCollapseOpenChange={onCollapseOpenChange}
      ></LlmSettingFieldItems>

      <FormField
        control={form.control}
        name={prefixName(prefix, 'prompt_config.prologue')}
        render={({ field }) => (
          <FormItem>
            <FormLabel tooltip={t('chat.setAnOpenerTip')}>
              {t('chat.setAnOpener')}
            </FormLabel>
            <FormControl>
              <Textarea
                {...field}
                dir={getDirAttribute(prologueValue || '')}
              ></Textarea>
            </FormControl>
            <FormMessage />
          </FormItem>
        )}
      />
      <KnowledgeBaseFormField
        name={datasetField}
        emptyDatasetHint={t('chat.datasetNoSearchableChunks', {
          defaultValue: 'No searchable chunks yet. Available after parsing.',
        })}
        workspaceScope={{
          tenantId: chatTenantId,
          sharedOnly: teamChat,
          unavailableHint: teamChat
            ? t('chat.datasetOutsideChatTeam', {
                defaultValue: 'Select a knowledge base shared with this team.',
              })
            : t('chat.datasetOutsideChatWorkspace', {
                defaultValue: 'Select a knowledge base in this workspace.',
              }),
        }}
      />
    </div>
  );
}
