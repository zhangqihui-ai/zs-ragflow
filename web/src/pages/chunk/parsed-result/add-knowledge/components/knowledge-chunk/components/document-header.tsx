import { Button } from '@/components/ui/button';
import {
  Popover,
  PopoverContent,
  PopoverTrigger,
} from '@/components/ui/popover';
import { TruncatedText } from '@/components/truncated-text';
import type { IKnowledgeFile } from '@/interfaces/database/dataset';
import { formatBytes } from '@/utils/file-util';
import { formatDate } from '@/utils/date';
import { FileText, Info, Maximize, Minimize } from 'lucide-react';
import { useTranslation } from 'react-i18next';

export default function DocumentHeader({
  file,
  focused,
  onToggle,
  pages,
}: {
  file?: IKnowledgeFile;
  focused: boolean;
  onToggle: () => void;
  pages: number;
}) {
  const { t } = useTranslation();
  const name = file?.name || '';
  const dot = name.lastIndexOf('.');
  const hasSuffix = dot > 0 && name.length - dot <= 10;
  const label = t(focused ? 'chunk.exitFocus' : 'chunk.focus');
  const size = file?.size != null ? formatBytes(file.size) : '';
  return (
    <div className="flex h-[52px] shrink-0 items-center gap-2 border-b border-border-button px-4 py-2">
      <FileText className="size-4 shrink-0" />
      <div className="flex min-w-0 flex-1 items-center font-semibold">
        <TruncatedText className="min-w-0 truncate" tooltip={name}>
          {hasSuffix ? name.slice(0, dot) : name}
        </TruncatedText>
        {hasSuffix && <span className="shrink-0">{name.slice(dot)}</span>}
      </div>
      {name && (
        <>
          <span className="hidden md:inline text-xs text-text-secondary">
            {size}
          </span>
          <Popover>
            <PopoverTrigger asChild>
              <Button variant="ghost" size="sm" title={t('chunk.details')}>
                <Info />
                <span className="hidden sm:inline">{t('chunk.details')}</span>
              </Button>
            </PopoverTrigger>
            <PopoverContent align="end" className="text-sm max-w-[90vw]">
              <p className="break-all font-medium mb-3">{name}</p>
              <dl className="grid grid-cols-[auto_1fr] gap-x-3 gap-y-2 text-xs">
                {size && (
                  <>
                    <dt>{t('chunk.size')}</dt>
                    <dd>{size}</dd>
                  </>
                )}
                {file?.create_date && (
                  <>
                    <dt>{t('chunk.uploadedTime')}</dt>
                    <dd>{formatDate(file.create_date)}</dd>
                  </>
                )}
                {pages > 0 && (
                  <>
                    <dt>{t('chunk.pdfPage')}</dt>
                    <dd>{pages}</dd>
                  </>
                )}
                {file?.chunk_num != null && (
                  <>
                    <dt>{t('chunk.chunkResult')}</dt>
                    <dd>{file.chunk_num}</dd>
                  </>
                )}
                {file?.token_num != null && (
                  <>
                    <dt>Tokens</dt>
                    <dd>{file.token_num}</dd>
                  </>
                )}
              </dl>
            </PopoverContent>
          </Popover>
        </>
      )}
      <Button
        size="sm"
        variant="outline"
        aria-pressed={focused}
        title={label}
        onClick={onToggle}
      >
        {focused ? <Minimize /> : <Maximize />}
        {label}
      </Button>
    </div>
  );
}
