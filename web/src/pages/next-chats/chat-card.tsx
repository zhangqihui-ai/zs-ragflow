import { HomeCard } from '@/components/home-card';
import { MoreButton } from '@/components/more-button';
import { TruncatedText } from '@/components/truncated-text';
import { useNavigatePage } from '@/hooks/logic-hooks/navigate-hooks';
import { IDialog } from '@/interfaces/database/chat';
import { ChatDropdown } from './chat-dropdown';
import { useEditChat } from './hooks/use-edit-chat';

export type IProps = {
  data: IDialog;
  showPrivilegeModal(): void;
} & Pick<ReturnType<typeof useEditChat>, 'showChatEditModal'>;

export function ChatCard({
  data,
  showChatEditModal,
  showPrivilegeModal,
}: IProps) {
  const { navigateToChat } = useNavigatePage();

  return (
    <HomeCard
      data={{
        name: data.name,
        description: data.description,
        avatar: data.icon,
        update_time: data.update_time,
      }}
      moreDropdown={
        <ChatDropdown
          chat={data}
          showChatEditModal={showChatEditModal}
          showPrivilegeModal={showPrivilegeModal}
        >
          <MoreButton></MoreButton>
        </ChatDropdown>
      }
      sharedBadge={
        data.creator_nickname && (
          <TruncatedText
            as="span"
            className="inline-block max-w-[120px] truncate rounded-sm bg-bg-card px-1 align-middle text-xs"
            tooltip={data.creator_nickname}
          >
            {data.creator_nickname}
          </TruncatedText>
        )
      }
      onClick={navigateToChat(data?.id)}
    />
  );
}
