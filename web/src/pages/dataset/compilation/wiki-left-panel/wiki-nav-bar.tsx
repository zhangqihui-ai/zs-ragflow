import { Button } from '@/components/ui/button';
import { SearchInput } from '@/components/ui/input';
import { Spin } from '@/components/ui/spin';
import { TreeView } from '@/components/ui/tree-view';
import { IArtifact } from '@/interfaces/database/dataset';
import { FileText, Folder } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import {
  useWikiNavigation,
  wikiArtifactTreeId,
} from './hooks/use-wiki-navigation';

const WikiSearchExpandAllId = 'wiki-search-expand-all';

type WikiNavBarProps = {
  selectedArtifact: IArtifact | null;
  onSelectArtifact: (artifact: IArtifact) => void;
};

export function WikiNavBar({
  selectedArtifact,
  onSelectArtifact,
}: WikiNavBarProps) {
  const { t } = useTranslation();
  const {
    searchString,
    keywords,
    searching,
    searchScrollRef,
    browseTree,
    topicsLoading,
    searchTree,
    searchLoading,
    searchError,
    retrySearch,
    searchHasMore,
    searchRemaining,
    fetchNextSearchPage,
    handleSearchChange,
  } = useWikiNavigation(onSelectArtifact);

  const selectedId = selectedArtifact && wikiArtifactTreeId(selectedArtifact);
  const handleLoadMore = () => void fetchNextSearchPage();
  const handleRetrySearch = () => void retrySearch();

  return (
    <div className="size-full flex flex-col gap-3">
      <SearchInput
        placeholder={t('common.search')}
        value={searchString}
        onChange={handleSearchChange}
      />
      <div hidden={searching} className="flex-1 min-h-0 overflow-y-auto pb-3">
        {browseTree.length > 0 ? (
          <TreeView
            data={browseTree}
            initialSelectedItemId={selectedId ?? undefined}
            defaultNodeIcon={Folder}
            defaultLeafIcon={FileText}
          />
        ) : (
          <div className="py-2 flex justify-center text-sm text-text-secondary">
            {topicsLoading ? <Spin size="small" /> : t('common.noDataFound')}
          </div>
        )}
      </div>
      {searching && (
        <div
          ref={searchScrollRef}
          className="flex-1 min-h-0 overflow-y-auto pb-3"
        >
          {searchTree.length > 0 && (
            <TreeView
              key={keywords}
              data={searchTree}
              initialSelectedItemId={selectedId ?? WikiSearchExpandAllId}
              expandAll
              defaultNodeIcon={Folder}
              defaultLeafIcon={FileText}
            />
          )}
          {searchLoading && (
            <div className="py-2 flex justify-center">
              <Spin size="small" />
            </div>
          )}
          {searchError && !searchLoading && (
            <div className="flex justify-center">
              <Button variant="ghost" size="sm" onClick={handleRetrySearch}>
                {t('knowledgeCompilation.navLoadFailed')}
              </Button>
            </div>
          )}
          {searchHasMore && !searchLoading && !searchError && (
            <div className="flex justify-center">
              <Button variant="ghost" size="sm" onClick={handleLoadMore}>
                {t('knowledgeCompilation.claimsLoadMore', {
                  remaining: searchRemaining,
                })}
              </Button>
            </div>
          )}
          {searchTree.length === 0 && !searchLoading && !searchError && (
            <div className="py-2 text-center text-sm text-text-secondary">
              {t('common.noDataFound')}
            </div>
          )}
        </div>
      )}
    </div>
  );
}
