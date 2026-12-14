import {
  AlertDialog,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogHeader,
  AlertDialogTitle,
} from '@/components/ui/alert-dialog';
import { Button } from '@/components/ui/button';
import message from '@/components/ui/message';
import { useApplyDatasetParserConfig } from '@/hooks/use-apply-dataset-parser-config';
import { useTranslation } from 'react-i18next';

type ApplyParserConfigDialogProps = {
  datasetId: string;
  open: boolean;
  onOpenChange: (open: boolean) => void;
};

export function ApplyParserConfigDialog({
  datasetId,
  open,
  onOpenChange,
}: ApplyParserConfigDialogProps) {
  const { t } = useTranslation();
  const { mutateAsync, isPending, error, reset } =
    useApplyDatasetParserConfig(datasetId);

  const handleCancel = () => {
    if (isPending) {
      return;
    }
    reset();
    onOpenChange(false);
  };

  const handleApply = async () => {
    if (isPending) {
      return;
    }
    try {
      await mutateAsync();
      message.success(t('knowledgeConfiguration.parserSettingsApplied'));
      onOpenChange(false);
    } catch {
      // Keep the dialog open so Yes can retry the operation.
    }
  };

  return (
    <AlertDialog open={open} onOpenChange={handleCancel}>
      <AlertDialogContent className="bg-bg-base">
        <AlertDialogHeader>
          <AlertDialogTitle>
            {t('knowledgeConfiguration.applyParserSettingsTitle')}
          </AlertDialogTitle>
          <AlertDialogDescription>
            {t('knowledgeConfiguration.parserSettingsChangeWarning')}
          </AlertDialogDescription>
          {error && (
            <p role="alert" className="text-state-error text-sm break-words">
              {t('knowledgeConfiguration.parserSettingsApplyFailed')}{' '}
              {error.message}
            </p>
          )}
        </AlertDialogHeader>
        <AlertDialogFooter>
          <Button
            type="button"
            variant="outline"
            className="bg-bg-input"
            disabled={isPending}
            onClick={handleApply}
          >
            {t('common.yes')}
          </Button>
          <AlertDialogCancel
            className="bg-text-primary text-bg-base hover:bg-text-primary/90 hover:text-bg-base focus-visible:bg-text-primary/90 focus-visible:text-bg-base"
            disabled={isPending}
          >
            {t('common.no')}
          </AlertDialogCancel>
        </AlertDialogFooter>
      </AlertDialogContent>
    </AlertDialog>
  );
}
