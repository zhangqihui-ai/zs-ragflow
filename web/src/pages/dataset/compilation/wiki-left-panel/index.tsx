import { Tabs, TabsList, TabsTrigger } from '@/components/ui/tabs';
import { IArtifact, IWikiSummaryDocument } from '@/interfaces/database/dataset';
import type { ReactNode } from 'react';
import { useTranslation } from 'react-i18next';

import { LeftPanelTab } from '../constants';
import { WikiGraphPanel } from './wiki-graph-panel';
import { WikiIndex } from './wiki-index';
import { WikiNavBar } from './wiki-nav-bar';
import { WikiSummaryList } from './wiki-summary-list';

type WikiLeftPanelProps = {
  tab: LeftPanelTab;
  onTabChange: (value: string) => void;
  selectedArtifact: IArtifact | null;
  onSelectArtifact: (artifact: IArtifact) => void;
  onClearArtifact: () => void;
  selectedDocumentId?: string;
  onSelectDocument: (document: IWikiSummaryDocument) => void;
  onSelectIndexArtifact: (artifact: IArtifact) => void;
  onSelectIndexDocument: (document: IWikiSummaryDocument) => void;
  indexShowsSummary: boolean;
  wikiFallback?: ReactNode;
};

export function WikiLeftPanel({
  tab,
  onTabChange,
  selectedArtifact,
  onSelectArtifact,
  onClearArtifact,
  selectedDocumentId,
  onSelectDocument,
  onSelectIndexArtifact,
  onSelectIndexDocument,
  indexShowsSummary,
  wikiFallback,
}: WikiLeftPanelProps) {
  const { t } = useTranslation();

  return (
    <aside className="size-full flex flex-col p-5">
      <Tabs value={tab} onValueChange={onTabChange} className="pb-5">
        <TabsList className="grid grid-cols-4 w-96 max-w-full">
          <TabsTrigger value={LeftPanelTab.Index}>
            {t('knowledgeCompilation.wikiIndex')}
          </TabsTrigger>
          <TabsTrigger value={LeftPanelTab.Contents}>
            {t('knowledgeCompilation.contents')}
          </TabsTrigger>
          <TabsTrigger value={LeftPanelTab.Summary}>
            {t('knowledgeCompilation.wikiSummary')}
          </TabsTrigger>
          <TabsTrigger value={LeftPanelTab.Graph}>
            {t('knowledgeCompilation.graph')}
          </TabsTrigger>
        </TabsList>
      </Tabs>

      <div className="flex flex-col flex-1 min-h-0 relative">
        {tab === LeftPanelTab.Index && (
          <WikiIndex
            selectedArtifact={indexShowsSummary ? null : selectedArtifact}
            selectedDocumentId={
              indexShowsSummary ? selectedDocumentId : undefined
            }
            onSelectArtifact={onSelectIndexArtifact}
            onSelectDocument={onSelectIndexDocument}
          />
        )}
        {tab === LeftPanelTab.Contents &&
          (wikiFallback ?? (
            <WikiNavBar
              selectedArtifact={selectedArtifact}
              onSelectArtifact={onSelectArtifact}
            />
          ))}
        {tab === LeftPanelTab.Summary && (
          <WikiSummaryList
            selectedDocumentId={selectedDocumentId}
            onSelect={onSelectDocument}
          />
        )}
        {tab === LeftPanelTab.Graph &&
          (wikiFallback ?? (
            <WikiGraphPanel
              selectedArtifact={selectedArtifact}
              onSelectArtifact={onSelectArtifact}
              onClearArtifact={onClearArtifact}
            />
          ))}
      </div>
    </aside>
  );
}
