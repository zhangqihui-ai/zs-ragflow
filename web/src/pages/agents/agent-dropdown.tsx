import {
  ConfirmDeleteDialog,
  ConfirmDeleteDialogNode,
} from '@/components/confirm-delete-dialog';
import { RenameDialog } from '@/components/rename-dialog';
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu';
import { AgentCategory } from '@/constants/agent';
import { AgentDropdownGuard } from '@/ee/pages/agents/agent-dropdown-guard';
import { useCopyPipeline, useDeleteAgent } from '@/hooks/use-agent-request';
import { useFetchUserInfo } from '@/hooks/use-user-setting-request';
import { IFlow } from '@/interfaces/database/agent';
import { Copy, PenLine, Tag, Trash2 } from 'lucide-react';
import {
  MouseEventHandler,
  PropsWithChildren,
  useCallback,
  useState,
} from 'react';
import { useTranslation } from 'react-i18next';
import { AgentTagEditor } from './agent-tag-editor';
import { useRenameAgent } from './use-rename-agent';

const PipelineNameLimit = 255;
const PipelineCopySuffix = ' - 副本';

export function AgentDropdown({
  children,
  showAgentRenameModal,
  agent,
  showPrivilegeModal,
}: PropsWithChildren &
  Pick<ReturnType<typeof useRenameAgent>, 'showAgentRenameModal'> & {
    agent: IFlow;
    showPrivilegeModal(): void;
  }) {
  const { t } = useTranslation();
  const { deleteAgent } = useDeleteAgent();
  const { copyPipeline, copying } = useCopyPipeline();
  const { data: userInfo } = useFetchUserInfo();
  const [tagEditorOpen, setTagEditorOpen] = useState(false);
  const [copyDialogOpen, setCopyDialogOpen] = useState(false);
  const canCopyPipeline =
    agent.canvas_category === AgentCategory.DataflowCanvas &&
    userInfo.id === agent.user_id;

  const handleShowAgentRenameModal: MouseEventHandler<HTMLDivElement> =
    useCallback(
      (e) => {
        e.stopPropagation();
        showAgentRenameModal(agent);
      },
      [agent, showAgentRenameModal],
    );

  const handleEditTags: MouseEventHandler<HTMLDivElement> = useCallback((e) => {
    e.stopPropagation();
    setTagEditorOpen(true);
  }, []);

  const handleOpenCopyDialog: MouseEventHandler<HTMLDivElement> = (e) => {
    e.stopPropagation();
    setCopyDialogOpen(true);
  };

  const handleCloseCopyDialog = () => {
    if (!copying) setCopyDialogOpen(false);
  };

  const handleCopyDialogClick: MouseEventHandler<HTMLDivElement> = (e) => {
    e.stopPropagation();
  };

  const handleCopyPipeline = (title: string) => {
    if (copying) return;
    copyPipeline(
      { canvasId: agent.id, title },
      {
        onSuccess: (copied) => {
          if (copied) setCopyDialogOpen(false);
        },
      },
    );
  };

  const handleDelete: MouseEventHandler<HTMLDivElement> = useCallback(() => {
    deleteAgent(agent.id);
  }, [agent.id, deleteAgent]);

  return (
    <>
      <DropdownMenu>
        <DropdownMenuTrigger asChild>{children}</DropdownMenuTrigger>
        <DropdownMenuContent>
          <AgentDropdownGuard
            agent={agent}
            showPrivilegeModal={showPrivilegeModal}
            manageItems={
              <>
                <DropdownMenuItem onClick={handleShowAgentRenameModal}>
                  {t('common.rename')} <PenLine />
                </DropdownMenuItem>
                <DropdownMenuItem onClick={handleEditTags}>
                  {t('flow.editTags')} <Tag />
                </DropdownMenuItem>
                {canCopyPipeline && (
                  <DropdownMenuItem
                    disabled={copying}
                    onClick={handleOpenCopyDialog}
                  >
                    {t('common.copy')} <Copy />
                  </DropdownMenuItem>
                )}
              </>
            }
            deleteItems={
              <>
                <DropdownMenuSeparator />
                <ConfirmDeleteDialog
                  onOk={handleDelete}
                  title={t('deleteModal.delAgent')}
                  content={{
                    node: (
                      <ConfirmDeleteDialogNode
                        avatar={{ avatar: agent.avatar, name: agent.title }}
                        name={agent.title}
                      />
                    ),
                  }}
                >
                  <DropdownMenuItem
                    className="text-state-error"
                    onSelect={(e) => {
                      e.preventDefault();
                    }}
                    onClick={(e) => {
                      e.stopPropagation();
                    }}
                  >
                    {t('common.delete')} <Trash2 />
                  </DropdownMenuItem>
                </ConfirmDeleteDialog>
              </>
            }
          />
        </DropdownMenuContent>
      </DropdownMenu>
      <AgentTagEditor
        agent={agent}
        open={tagEditorOpen}
        onOpenChange={setTagEditorOpen}
      />
      {copyDialogOpen && (
        <div onClick={handleCopyDialogClick}>
          <RenameDialog
            initialName={
              Array.from(agent.title?.trim() || '数据管道')
                .slice(0, PipelineNameLimit - PipelineCopySuffix.length)
                .join('') + PipelineCopySuffix
            }
            hideModal={handleCloseCopyDialog}
            onOk={handleCopyPipeline}
            loading={copying}
          />
        </div>
      )}
    </>
  );
}
