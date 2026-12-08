import { ConfirmDeleteDialog } from '@/components/confirm-delete-dialog';
import CopyToClipboard from '@/components/copy-to-clipboard';
import { Button } from '@/components/ui/button';
import { useChatMcpPublication } from '@/hooks/use-chat-request';
import { publishedChatMcpPath } from '@/utils/api';
import { useTranslation } from 'react-i18next';
import { ChatApiKeyAccess } from './chat-api-key-access';

export function ChatMcpAccess({ chatId }: { chatId: string }) {
  const { t } = useTranslation();
  const {
    published,
    isPending,
    isError,
    refetch,
    isSaving,
    saveFailed,
    update,
  } = useChatMcpPublication(chatId);

  function publish() {
    update(true);
  }

  function revoke() {
    update(false);
  }

  function reload() {
    void refetch();
  }

  if (isPending) {
    return <p role="status">{t('mcp.loadingPublication')}</p>;
  }
  if (isError) {
    return (
      <div className="space-y-2">
        <p role="alert">{t('mcp.publicationUnavailable')}</p>
        <Button type="button" variant="outline" onClick={reload}>
          {t('dashboard.retry')}
        </Button>
      </div>
    );
  }

  const address = new URL(publishedChatMcpPath(chatId), window.location.origin)
    .href;
  const config = JSON.stringify(
    {
      mcpServers: {
        [`zs-rag-chat-${chatId}`]: {
          type: 'streamable-http',
          url: address,
          headers: { Authorization: 'Bearer <RAGFLOW_API_KEY>' },
        },
      },
    },
    null,
    2,
  );

  return (
    <div className="space-y-4">
      <p>{t('mcp.publishChatHelp')}</p>
      {published ? (
        <>
          <div className="flex items-center gap-2 rounded-md border border-border-button bg-bg-card p-2">
            <code className="min-w-0 flex-1 break-all">{address}</code>
            <CopyToClipboard
              text={address}
              type="button"
              aria-label={t('mcp.copyChatAddress')}
            />
          </div>
          <ChatApiKeyAccess />
          <div>
            <div className="flex items-center justify-between gap-2">
              <h3 className="font-medium text-text-primary">
                {t('mcp.connectionConfig')}
              </h3>
              <CopyToClipboard
                text={config}
                type="button"
                aria-label={t('mcp.copyConnectionConfig')}
              />
            </div>
            <p>{t('mcp.connectionConfigHelp')}</p>
            <pre className="mt-2 overflow-x-auto rounded-md border border-border-button bg-bg-card p-3 text-xs">
              <code>{config}</code>
            </pre>
          </div>
          <div className="space-y-1">
            <code className="text-text-primary">zs-rag_ask</code>
            <p>{t('mcp.publishedAskHelp')}</p>
          </div>
          <ConfirmDeleteDialog
            title={t('mcp.revokePublication')}
            content={{ title: t('mcp.revokePublicationHelp') }}
            onOk={revoke}
            okButtonText={t('mcp.revokePublication')}
          >
            <Button type="button" variant="outline" disabled={isSaving}>
              {t('mcp.revokePublication')}
            </Button>
          </ConfirmDeleteDialog>
        </>
      ) : (
        <Button type="button" onClick={publish} disabled={isSaving}>
          {t('mcp.publishChat')}
        </Button>
      )}
      {saveFailed && <p role="alert">{t('mcp.publicationUpdateFailed')}</p>}
    </div>
  );
}
