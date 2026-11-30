import CopyToClipboard from '@/components/copy-to-clipboard';
import { SelectWithSearch } from '@/components/originui/select-with-search';
import { ButtonLoading } from '@/components/ui/button';
import { Switch } from '@/components/ui/switch';
import { useFetchChat, usePatchChat } from '@/hooks/use-chat-request';
import {
  useCreateSystemToken,
  useFetchSystemTokenList,
  useFetchUserInfo,
} from '@/hooks/use-user-setting-request';
import { OpenAIChatModel } from '@/interfaces/database/chat';
import chatService from '@/services/next-chat-service';
import { OpenAIChatApiPath } from '@/utils/api';
import { useQuery } from '@tanstack/react-query';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';

const OpenAIChatKeys = {
  models: (userId: string, keyId: string) =>
    ['openAIChatModels', userId, keyId] as const,
};

const OpenAIChatOptions = [
  {
    field: 'openai_reference_appendix',
    label: 'chat.openAIReferenceAppendix',
  },
  {
    field: 'openai_return_reasoning',
    label: 'chat.openAIReturnReasoning',
  },
] as const;

function CopyField({ label, value }: { label: string; value: string }) {
  return (
    <div className="space-y-1">
      <div className="font-medium text-text-primary">{label}</div>
      <div className="flex items-center gap-2 rounded-md border border-border-button bg-bg-card px-3 py-1">
        <code className="min-w-0 flex-1 break-all">{value}</code>
        <CopyToClipboard
          type="button"
          className="shrink-0"
          text={value}
          aria-label={label}
        />
      </div>
    </div>
  );
}

export function OpenAIChatAccess({ chatId }: { chatId: string }) {
  const { t } = useTranslation();
  const { data: chat } = useFetchChat(chatId);
  const { patchChat, loading: savingOptions } = usePatchChat();
  const { data: user, loading: loadingUser } = useFetchUserInfo();
  const { data: tokens, loading: loadingTokens } = useFetchSystemTokenList();
  const { createToken, loading: creatingToken } = useCreateSystemToken();
  const [selectedKeyId, setSelectedKeyId] = useState('');
  const keys = (tokens ?? [])
    .filter((key) => user?.id && key.user_id === user.id && !key.dialog_id)
    .map(({ token, create_time }, index) => ({
      token,
      label: `API Key ••••${token.slice(-4)}`,
      value: `${create_time}-${token.slice(-4)}-${index}`,
    }));
  const selected = keys.find((key) => key.value === selectedKeyId) ?? keys[0];
  const baseUrl = new URL(OpenAIChatApiPath, location.origin).href;

  const catalog = useQuery({
    queryKey: OpenAIChatKeys.models(user?.id ?? '', selected?.value ?? ''),
    enabled: !!selected,
    gcTime: 0,
    retry: false,
    queryFn: async ({ signal }): Promise<OpenAIChatModel[]> => {
      const response = await chatService.listOpenAIChatModels(
        {
          headers: { Authorization: `Bearer ${selected?.token}` },
          signal,
          skipToken: true,
          skipGlobalErrorNotification: true,
          validateStatus: () => true,
        },
        true,
      );
      if (response.status !== 200 || response.data.object !== 'list') {
        throw new Error('Unable to load chat models');
      }
      return response.data.data;
    },
  });
  const model = catalog.data?.find((entry) => entry.chat_id === chatId)?.id;
  const requestExample = model
    ? [
        `POST ${baseUrl}/chat/completions`,
        'Authorization: Bearer <API_KEY>',
        'Content-Type: application/json',
        '',
        JSON.stringify(
          {
            model,
            messages: [
              { role: 'user', content: t('chat.openAIExampleQuestion') },
            ],
            stream: false,
          },
          null,
          2,
        ),
      ].join('\n')
    : '';

  const handleCreateKey = async () => {
    await createToken({});
  };

  const handleOptionChange =
    (field: (typeof OpenAIChatOptions)[number]['field']) =>
    (checked: boolean) => {
      void patchChat({
        chatId,
        params: { prompt_config: { [field]: checked } },
      }).catch(() => {});
    };

  return (
    <div className="space-y-4 rounded-lg border border-border-button bg-bg-base p-4">
      <p>{t('chat.openAIEmbedDescription')}</p>
      {OpenAIChatOptions.map(({ field, label }) => (
        <div
          key={field}
          className="flex items-center justify-between gap-3 rounded-md border border-border-button bg-bg-card p-3"
        >
          <p className="min-w-0 break-words font-medium text-text-primary">
            {t(label)}
          </p>
          <Switch
            aria-label={t(label)}
            checked={chat.prompt_config?.[field] !== false}
            disabled={!chat.id || savingOptions}
            onCheckedChange={handleOptionChange(field)}
          />
        </div>
      ))}
      <CopyField label="Base URL" value={baseUrl} />
      {selected ? (
        <div className="space-y-1">
          <div className="font-medium text-text-primary">
            {t('chat.apiKey')}
          </div>
          <div className="flex items-center gap-2">
            <SelectWithSearch
              options={keys.map(({ label, value }) => ({ label, value }))}
              value={selected.value}
              onChange={setSelectedKeyId}
              triggerClassName="min-w-0 flex-1"
            />
            <CopyToClipboard
              type="button"
              text={selected.token}
              aria-label={t('chat.apiKey')}
              className="shrink-0"
            />
          </div>
        </div>
      ) : loadingUser || loadingTokens ? (
        <p role="status">{t('chat.openAIEmbedLoading')}</p>
      ) : (
        <ButtonLoading
          type="button"
          variant="secondary"
          loading={creatingToken}
          onClick={handleCreateKey}
        >
          {t('chat.createNewKey')}
        </ButtonLoading>
      )}
      {model && (
        <>
          <CopyField label={t('chat.openAIChatModel')} value={model} />
          <div className="space-y-1">
            <div className="flex items-center justify-between">
              <span className="font-medium text-text-primary">
                {t('chat.openAIRequestExample')}
              </span>
              <CopyToClipboard
                type="button"
                text={requestExample}
                aria-label={t('chat.openAIRequestExample')}
              />
            </div>
            <pre className="max-h-60 whitespace-pre-wrap break-all overflow-auto rounded-md bg-bg-card p-3 text-xs">
              {requestExample}
            </pre>
          </div>
        </>
      )}
      {catalog.isFetching && (
        <p role="status">{t('chat.openAIEmbedLoading')}</p>
      )}
      {catalog.isError && <p role="alert">{t('chat.openAIEmbedLoadError')}</p>}
      {selected && catalog.isSuccess && !model && (
        <p role="status">{t('chat.openAIEmbedUnavailable')}</p>
      )}
    </div>
  );
}
