import CopyToClipboard from '@/components/copy-to-clipboard';
import { SelectWithSearch } from '@/components/originui/select-with-search';
import { ButtonLoading } from '@/components/ui/button';
import {
  useCreateSystemToken,
  useFetchSystemTokenList,
  useFetchUserInfo,
} from '@/hooks/use-user-setting-request';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';

export function useChatApiKey() {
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
  return {
    userId: user?.id,
    selected,
    keys,
    setSelectedKeyId,
    loadingUser,
    loadingTokens,
    createToken,
    creatingToken,
  };
}

export function ChatApiKeyField({
  apiKey,
}: {
  apiKey: ReturnType<typeof useChatApiKey>;
}) {
  const { t } = useTranslation();
  const {
    selected,
    keys,
    setSelectedKeyId,
    loadingUser,
    loadingTokens,
    createToken,
    creatingToken,
  } = apiKey;

  async function handleCreateKey() {
    await createToken({});
  }

  return (
    <>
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
    </>
  );
}

export function ChatApiKeyAccess() {
  const apiKey = useChatApiKey();
  return <ChatApiKeyField apiKey={apiKey} />;
}
