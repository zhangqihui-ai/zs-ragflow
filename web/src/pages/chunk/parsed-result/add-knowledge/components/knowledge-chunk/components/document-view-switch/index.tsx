import DocumentPreview from '@/components/document-preview';
import { Button } from '@/components/ui/button';
import { Segmented, type SegmentedValue } from '@/components/ui/segmented';
import { cn } from '@/lib/utils';
import Representation, {
  type ClaimsPanelState,
  type ClickableNode,
  type EvidencePanelState,
} from '@/pages/chunk/representation';
import { ArrowLeft, FileText, Link2, Link2Off } from 'lucide-react';
import {
  useCallback,
  useState,
  type ComponentType,
  type ReactNode,
} from 'react';
import { useTranslation } from 'react-i18next';
import { ChunkPdf, type PdfControls } from './pdf';

export type ArtifactPanel = ComponentType<{
  onChangeKind: () => void;
  children: ReactNode;
}>;
interface DocumentViewSwitchProps {
  artifactPanel?: ArtifactPanel;
  fileType: string;
  url: string;
  positions?: number[][];
  selectedText?: string;
  pdf: PdfControls;
  onToggleLink: () => void;
  onChunkIdsChange: (chunkIds: string[]) => void;
  onClaimsPanelChange: (panel: ClaimsPanelState | null) => void;
  onEvidencePanelChange: (panel: EvidencePanelState | null) => void;
}

export default function DocumentViewSwitch({
  artifactPanel: Panel,
  fileType,
  url,
  positions,
  selectedText,
  pdf,
  onToggleLink,
  onChunkIdsChange,
  onClaimsPanelChange,
  onEvidencePanelChange,
}: DocumentViewSwitchProps) {
  const { t } = useTranslation();
  const [artifact, setArtifact] = useState(false);
  const [peekingSource, setPeekingSource] = useState(false);
  const clear = useCallback(() => onChunkIdsChange([]), [onChunkIdsChange]);
  const handleNodeClick = useCallback(
    (node: ClickableNode) => onChunkIdsChange(node.source_chunk_ids ?? []),
    [onChunkIdsChange],
  );
  function change(value: SegmentedValue) {
    if (value === 'preview' && artifact) {
      clear();
      onClaimsPanelChange(null);
      onEvidencePanelChange(null);
      setPeekingSource(false);
    }
    setArtifact(value === 'artifact');
  }
  function openSourcePreview() {
    setPeekingSource(true);
  }
  function backToStructure() {
    setPeekingSource(false);
  }
  const showingPreview = !artifact || peekingSource;
  const representation = (
    <Representation
      onNodeClick={handleNodeClick}
      onClaimsPanelChange={onClaimsPanelChange}
      onEvidencePanelChange={onEvidencePanelChange}
    />
  );
  return (
    <article className="@container relative flex flex-col h-full min-h-0">
      <div className="flex h-12 items-center justify-between px-3 gap-2 shrink-0">
        {peekingSource ? (
          <Button
            variant="outline"
            size="sm"
            className="gap-1 px-2 text-xs"
            onClick={backToStructure}
          >
            <ArrowLeft className="size-3.5" />
            <span>{t('chunk.backToStructure')}</span>
          </Button>
        ) : (
          <Segmented
            buttonSize="xs"
            className="gap-0"
            options={[
              { label: t('common.preview'), value: 'preview' },
              { label: 'Artifact', value: 'artifact' },
            ]}
            value={artifact ? 'artifact' : 'preview'}
            onChange={change}
          />
        )}
        <div className="flex items-center gap-1.5">
          {artifact && !peekingSource && (
            <Button
              variant="outline"
              size="sm"
              className="gap-1 px-2 text-xs"
              onClick={openSourcePreview}
              title={t('chunk.viewOriginal')}
            >
              <FileText className="size-3.5" />
              <span className="hidden @[270px]:inline">
                {t('chunk.viewOriginal')}
              </span>
            </Button>
          )}
          {showingPreview &&
            ['pdf', 'docx', 'xls', 'xlsx', 'csv', 'txt', 'json'].includes(
              fileType,
            ) && (
              <Button
                variant={pdf.linked ? 'secondary' : 'outline'}
                size="sm"
                className="gap-1 px-2 text-xs aria-pressed:text-[var(--dashboard-blue)] aria-pressed:border-[var(--dashboard-blue)] aria-pressed:bg-[color-mix(in_srgb,var(--dashboard-blue)_8%,transparent)]"
                onClick={onToggleLink}
                aria-pressed={pdf.linked}
                title={t('chunk.sync')}
                aria-label={t('chunk.sync')}
              >
                {pdf.linked ? <Link2 /> : <Link2Off />}
                <span className="hidden @[290px]:inline">
                  {t('chunk.sync')}
                </span>
              </Button>
            )}
        </div>
      </div>
      {artifact && (
        <div
          className={cn(
            'flex-1 min-h-0 overflow-hidden px-3 pb-3 [&>section]:h-full',
            peekingSource && 'hidden',
          )}
        >
          {Panel ? (
            <Panel onChangeKind={clear}>{representation}</Panel>
          ) : (
            representation
          )}
        </div>
      )}
      {showingPreview &&
        (fileType === 'pdf' ? (
          <ChunkPdf url={url} {...pdf} />
        ) : (
          <div className="flex-1 overflow-hidden p-3 [&>section]:h-full">
            <DocumentPreview
              className="h-full min-h-0 overflow-auto [&_img]:max-w-full [&_img]:h-auto"
              fileType={fileType}
              url={url}
              positions={pdf.linked ? positions : undefined}
              selectedText={pdf.linked ? selectedText : undefined}
            />
          </div>
        ))}
    </article>
  );
}
