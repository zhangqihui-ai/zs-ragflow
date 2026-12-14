import MarkdownEditor from '@/components/markdown-editor';
import { Card } from '@/components/ui/card';
import {
  ResizableHandle,
  ResizablePanel,
  ResizablePanelGroup,
} from '@/components/ui/resizable';
import { GenerateType } from '@/constants/knowledge';
import {
  useGenerateStatus,
  useTraceRunData,
} from '@/hooks/use-dataset-generate';
import {
  useFetchArtifactTopicList,
  useFetchArtifactPage,
  useFetchKnowledgeBaseConfiguration,
  useKnowledgeBaseId,
} from '@/hooks/use-knowledge-request';
import { WikiSummaryKeys } from '@/hooks/use-wiki-summary-request';
import { WikiIndexKey } from '@/hooks/use-wiki-index';
import type {
  IArtifact,
  IWikiSummaryDocument,
} from '@/interfaces/database/dataset';
import { useQueryClient } from '@tanstack/react-query';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Link, useSearchParams } from 'react-router';

import { LeftPanelTab, ViewMode } from './constants';
import CompilationEmptyState from './empty-state';
import { useCompilationArtifact } from './hooks/use-compilation-artifact';
import { useRunEndEffect } from './hooks/use-run-end-effect';
import { CompilationLoadingCard } from './loading-card';
import { WikiDetailContent } from './wiki-detail-content';
import { WikiLeftPanel } from './wiki-left-panel';
import { WikiSummaryDetail } from './wiki-summary-detail';

export function LlmWikiView() {
  const [query] = useSearchParams();
  const pageId = query.get('wiki_page_id');
  const pageType = query.get('wiki_type');
  const slug = query.get('wiki_slug');
  if (pageId && pageType && slug) {
    return (
      <CitedWikiEntry
        pageId={pageId}
        pageType={pageType}
        slug={slug}
        documentId={query.get('wiki_document_id') ?? undefined}
      />
    );
  }
  return <WikiLibraryView />;
}

function CitedWikiEntry({
  pageId,
  pageType,
  slug,
  documentId,
}: {
  pageId: string;
  pageType: string;
  slug: string;
  documentId?: string;
}) {
  const { t } = useTranslation();
  const { data, loading } = useFetchArtifactPage(
    { page_type: pageType, slug, title: '' },
    true,
    { pageId, documentId },
  );

  if (loading && !data) return <CompilationLoadingCard />;

  return (
    <Card className="flex min-h-0 flex-1 flex-col border-border-button">
      <div className="space-y-2 border-b border-border-button p-4">
        <Link
          className="text-sm text-accent-primary hover:underline"
          to={{ search: '' }}
        >
          {t('chat.citationWikiBack', { defaultValue: 'Back to Wiki entries' })}
        </Link>
        {data && (
          <h3 className="break-words text-lg font-medium">
            {data.title || slug}
          </h3>
        )}
      </div>
      {data ? (
        <div className="min-h-0 flex-1 overflow-y-auto px-4">
          <MarkdownEditor content={data.content_md_rendered ?? ''} readOnly />
        </div>
      ) : (
        <p role="status" className="p-4 text-sm text-text-secondary">
          {t('chat.citationWikiUnavailable', {
            defaultValue:
              'This Wiki entry is unavailable or you no longer have access.',
          })}
        </p>
      )}
    </Card>
  );
}

function WikiLibraryView() {
  const [leftTab, setLeftTab] = useState<LeftPanelTab>(LeftPanelTab.Index);
  const [indexShowsSummary, setIndexShowsSummary] = useState(false);
  const [selectedDocument, setSelectedDocument] =
    useState<IWikiSummaryDocument>();
  const datasetId = useKnowledgeBaseId();
  const queryClient = useQueryClient();
  useFetchKnowledgeBaseConfiguration();
  const { topics, loading: topicListLoading } = useFetchArtifactTopicList({
    enabled:
      leftTab === LeftPanelTab.Contents || leftTab === LeftPanelTab.Graph,
  });
  const {
    selectedArtifact,
    selectedVersion,
    selectVersion,
    handleSelectArtifact,
    clearSelectedArtifact,
  } = useCompilationArtifact();

  const { data: artifactRunData } = useTraceRunData(GenerateType.Artifact);
  const { status: artifactStatus } = useGenerateStatus(artifactRunData);

  const refreshWikiIndexAndSummaries = () => {
    void queryClient.invalidateQueries({
      queryKey: WikiSummaryKeys.all(datasetId),
    });
    void queryClient.invalidateQueries({ queryKey: WikiIndexKey(datasetId) });
  };
  useRunEndEffect(artifactStatus, refreshWikiIndexAndSummaries);

  const handleLeftTabChange = (value: string) => {
    setLeftTab(value as LeftPanelTab);
  };
  const handleSelectIndexArtifact = (artifact: IArtifact) => {
    handleSelectArtifact(artifact);
    setIndexShowsSummary(false);
  };
  const handleSelectIndexDocument = (document: IWikiSummaryDocument) => {
    setSelectedDocument(document);
    setIndexShowsSummary(true);
  };

  let wikiFallback;
  if (topics.length === 0) {
    wikiFallback = topicListLoading ? (
      <CompilationLoadingCard />
    ) : (
      <CompilationEmptyState type={ViewMode.LlmWiki} data={artifactRunData} />
    );
  }
  const detail =
    leftTab === LeftPanelTab.Summary ||
    (leftTab === LeftPanelTab.Index && indexShowsSummary)
      ? selectedDocument && (
          <WikiSummaryDetail
            key={selectedDocument.id}
            document={selectedDocument}
          />
        )
      : selectedArtifact && (
          <WikiDetailContent
            selectedArtifact={selectedArtifact}
            selectedVersion={selectedVersion}
            onSelectVersion={selectVersion}
            onSelectArtifact={handleSelectArtifact}
          />
        );

  return (
    <Card className="flex-1 min-h-0 overflow-hidden flex border-border-button rounded-xl flex-col">
      <ResizablePanelGroup direction="horizontal" className="flex-1">
        <ResizablePanel id="wiki-left" order={1} defaultSize={50}>
          <WikiLeftPanel
            tab={leftTab}
            onTabChange={handleLeftTabChange}
            selectedArtifact={selectedArtifact}
            onSelectArtifact={handleSelectArtifact}
            onClearArtifact={clearSelectedArtifact}
            selectedDocumentId={selectedDocument?.id}
            onSelectDocument={setSelectedDocument}
            onSelectIndexArtifact={handleSelectIndexArtifact}
            onSelectIndexDocument={handleSelectIndexDocument}
            indexShowsSummary={indexShowsSummary}
            wikiFallback={wikiFallback}
          />
        </ResizablePanel>
        {detail && (
          <>
            <ResizableHandle withHandle />
            <ResizablePanel id="wiki-detail" order={2}>
              {detail}
            </ResizablePanel>
          </>
        )}
      </ResizablePanelGroup>
    </Card>
  );
}
