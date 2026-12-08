import { usePatchChat } from '@/hooks/use-chat-request';
import { useFetchUserInfo } from '@/hooks/use-user-setting-request';
import type { ChatPermission, IDialog } from '@/interfaces/database/chat';
import { useState } from 'react';

export function useEditChat() {
  const [chat, showChatEditModal] = useState<IDialog>();
  const { patchChat, loading } = usePatchChat();
  const { data: user } = useFetchUserInfo();
  const canChangePermission = !!chat && (chat.user_id || chat.tenant_id) === user.id;

  function hideChatEditModal() {
    showChatEditModal(undefined);
  }

  async function saveChat(name: string, permission?: ChatPermission) {
    if (!chat) return;
    const changePermission = canChangePermission && permission && permission !== chat.permission;
    const code = await patchChat({
      chatId: chat.id,
      params: changePermission ? { name, permission } : { name },
    });
    if (code === 0) hideChatEditModal();
  }

  return { chat, loading, canChangePermission, showChatEditModal, hideChatEditModal, saveChat };
}
