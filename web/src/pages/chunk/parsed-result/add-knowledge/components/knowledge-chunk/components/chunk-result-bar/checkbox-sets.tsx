import { Button } from '@/components/ui/button';
import { Checkbox } from '@/components/ui/checkbox';
import { Label } from '@/components/ui/label';
import { useDatasetEditButtonDisabled } from '@/ee/hooks/logic-hooks/use-permission';
import type { CheckedState } from '@radix-ui/react-checkbox';
import { useTranslation } from 'react-i18next';

interface Props {
  selectAllChunk: (checked: boolean) => void;
  removeChunk: () => void;
  switchChunk: (available: number) => void;
  allChecked: boolean;
  count: number;
}

export default function CheckboxSets({
  selectAllChunk,
  removeChunk,
  switchChunk,
  allChecked,
  count,
}: Props) {
  const readOnly = useDatasetEditButtonDisabled();
  const { t } = useTranslation();
  if (readOnly) return null;
  function select(value: CheckedState) {
    selectAllChunk(value === true);
  }
  function clear() {
    selectAllChunk(false);
  }
  function enable() {
    switchChunk(1);
  }
  function disable() {
    switchChunk(0);
  }
  return (
    <>
      <Label className="flex items-center gap-2 text-xs text-text-secondary whitespace-nowrap">
        <Checkbox
          aria-label={t('chunk.selectAll')}
          onCheckedChange={select}
          checked={allChecked || (count > 0 && 'indeterminate')}
        />
        {count > 0 ? (
          <span>
            {t('common.selected')} {count}
          </span>
        ) : (
          <span className="hidden @[530px]:inline">{t('chunk.selectAll')}</span>
        )}
      </Label>
      {count > 0 && (
        <div className="ms-auto flex items-center gap-1">
          <Button variant="outline" size="xs" onClick={enable}>
            {t('chunk.enable')}
          </Button>
          <Button variant="outline" size="xs" onClick={disable}>
            {t('chunk.disable')}
          </Button>
          <Button variant="danger" size="xs" onClick={removeChunk}>
            {t('chunk.delete')}
          </Button>
          <Button variant="ghost" size="xs" onClick={clear}>
            {t('common.cancel')}
          </Button>
        </div>
      )}
    </>
  );
}
