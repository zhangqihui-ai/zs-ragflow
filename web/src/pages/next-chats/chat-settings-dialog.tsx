import { ButtonLoading } from '@/components/ui/button';
import {
  Dialog,
  DialogContent,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog';
import { Input } from '@/components/ui/input';
import type { ChatPermission } from '@/interfaces/database/chat';
import { useState, type ChangeEvent, type FormEvent } from 'react';
import { useTranslation } from 'react-i18next';

export function ChatSettingsDialog({
  loading,
  onClose,
  onSubmit,
  chat,
  canChangePermission = true,
}: {
  loading: boolean;
  onClose: () => void;
  onSubmit: (name: string, permission?: ChatPermission) => Promise<void>;
  chat?: { name: string; permission?: ChatPermission | '' };
  canChangePermission?: boolean;
}) {
  const { t } = useTranslation();
  const [name, setName] = useState(chat?.name ?? '');

  function handleNameChange(event: ChangeEvent<HTMLInputElement>) {
    setName(event.target.value);
  }

  function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    const fields = new FormData(event.currentTarget);
    const trimmedName = name.trim();
    if (trimmedName && !loading) {
      const permission = fields.get('permission');
      void onSubmit(
        trimmedName,
        permission === 'team' || permission === 'me' ? permission : undefined,
      );
    }
  }

  return (
    <Dialog open onOpenChange={(open) => !open && !loading && onClose()}>
      <DialogContent className="sm:max-w-[425px]">
        <DialogHeader>
          <DialogTitle>
            {chat ? t('chat.editChat') : t('chat.createChat')}
          </DialogTitle>
        </DialogHeader>
        <form className="space-y-5" onSubmit={submit}>
          <label className="grid gap-2 text-sm">
            {t('common.name')}
            <Input
              name="name"
              value={name}
              onChange={handleNameChange}
              placeholder={t('common.namePlaceholder')}
              autoComplete="off"
              required
            />
          </label>
          {canChangePermission && (
            <label className="grid gap-2 text-sm">
              可见范围
              <select
                name="permission"
                defaultValue={chat ? chat.permission || '' : 'me'}
                className="h-9 w-full rounded-md border border-border-default bg-bg-input px-3 text-sm"
              >
                {chat && !chat.permission && (
                  <option value="" disabled>
                    沿用当前设置
                  </option>
                )}
                <option value="me">个人 · 仅自己可见</option>
                <option value="team">当前团队空间 · 空间成员可见</option>
              </select>
            </label>
          )}
          <DialogFooter>
            <ButtonLoading
              type="submit"
              loading={loading}
              data-creation-action={!chat}
            >
              {t('common.save')}
            </ButtonLoading>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  );
}
