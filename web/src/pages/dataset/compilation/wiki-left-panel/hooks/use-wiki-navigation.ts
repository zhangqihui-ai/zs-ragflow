import { TreeDataItem } from '@/components/ui/tree-view';
import {
  useFetchArtifactFolderPages,
  useFetchArtifactList,
  useFetchArtifactTopicList,
} from '@/hooks/use-knowledge-request';
import { IArtifact } from '@/interfaces/database/dataset';
import { useDebounce } from 'ahooks';
import { useCallback, useRef, useState } from 'react';
import { useTranslation } from 'react-i18next';

type WikiFolder = {
  id: string;
  name: string;
  children: Map<string, WikiFolder>;
  pages: TreeDataItem[];
  onClick?: () => void;
};

function addFolder(
  roots: Map<string, WikiFolder>,
  topic: string,
): WikiFolder | undefined {
  let children = roots;
  let folder: WikiFolder | undefined;
  let path = '';
  for (const name of topic
    .split('/')
    .map((part) => part.trim())
    .filter(Boolean)) {
    path = path ? `${path}/${name}` : name;
    folder = children.get(name);
    if (!folder) {
      folder = { id: path, name, children: new Map(), pages: [] };
      children.set(name, folder);
    }
    children = folder.children;
  }
  return folder;
}

export function wikiArtifactTreeId(artifact: IArtifact) {
  return `page:${artifact.page_type ?? ''}/${artifact.slug}`;
}

function toTreeItems(folders: Map<string, WikiFolder>): TreeDataItem[] {
  return Array.from(
    folders.values(),
    ({ id, name, children, pages, onClick }) => ({
      id: `folder:${id}`,
      name,
      hasChildren: true,
      children: [...toTreeItems(children), ...pages],
      onClick,
    }),
  );
}

export function useWikiNavigation(
  onSelectArtifact: (artifact: IArtifact) => void,
) {
  const { t } = useTranslation();
  const searchScrollRef = useRef<HTMLDivElement>(null);
  const [searchString, setSearchString] = useState('');
  const [requestedPages, setRequestedPages] = useState(
    new Map<string, number>(),
  );
  const keywords = searchString.trim().toLowerCase();
  const debouncedKeywords = useDebounce(keywords, { wait: 500 });
  const searching = Boolean(keywords);
  const searchPending = searching && keywords !== debouncedKeywords;
  const { topics, loading: topicsLoading } = useFetchArtifactTopicList();
  const folders = useFetchArtifactFolderPages(requestedPages);
  const search = useFetchArtifactList({
    keywords: debouncedKeywords,
    enabled: searching && !searchPending,
  });

  const handleSearchChange = (event: React.ChangeEvent<HTMLInputElement>) => {
    setSearchString(event.target.value);
    searchScrollRef.current?.scrollTo(0, 0);
  };

  const handleOpenFolder = useCallback((path: string) => {
    setRequestedPages((current) =>
      current.has(path) ? current : new Map(current).set(path, 1),
    );
  }, []);

  function toPageItem(artifact: IArtifact): TreeDataItem {
    return {
      id: wikiArtifactTreeId(artifact),
      name: artifact.title || artifact.slug,
      entityType: artifact.page_type,
      onClick: () => onSelectArtifact(artifact),
    };
  }

  const browseRoots = new Map<string, WikiFolder>();
  for (const topic of topics) {
    const folder = addFolder(browseRoots, topic.topic);
    if (!folder) continue;
    folder.onClick = () => handleOpenFolder(folder.id);
    const result = folders.get(folder.id);
    if (!result || result.loading) {
      folder.pages.push({
        id: `loading:${folder.id}`,
        name: t('knowledgeCompilation.navLoading'),
      });
    }
    if (!result) continue;
    folder.pages.unshift(...result.artifacts.map(toPageItem));
    if (result.retry) {
      folder.pages.push({
        id: `retry:${folder.id}`,
        name: t('knowledgeCompilation.navChildLoadFailed'),
        onClick: result.retry,
      });
    } else if (!result.loading && result.artifacts.length < result.total) {
      const nextPage = (requestedPages.get(folder.id) ?? 0) + 1;
      folder.pages.push({
        id: `more:${folder.id}`,
        name: t('knowledgeCompilation.claimsLoadMore', {
          remaining: result.total - result.artifacts.length,
        }),
        onClick: () =>
          setRequestedPages((current) =>
            new Map(current).set(folder.id, nextPage),
          ),
      });
    }
  }

  const searchRoots = new Map<string, WikiFolder>();
  const rootPages: TreeDataItem[] = [];
  if (searching && !searchPending) {
    for (const artifact of search.artifacts) {
      const folder = addFolder(searchRoots, artifact.topic ?? '');
      (folder?.pages ?? rootPages).push(toPageItem(artifact));
    }
  }

  return {
    searchString,
    keywords,
    searching,
    searchScrollRef,
    browseTree: toTreeItems(browseRoots),
    topicsLoading,
    searchTree: [...toTreeItems(searchRoots), ...rootPages],
    searchLoading: searchPending || search.loading,
    searchError: !searchPending && search.error,
    retrySearch: search.refetch,
    searchHasMore: !searchPending && search.hasMore,
    searchRemaining: search.total - search.artifacts.length,
    fetchNextSearchPage: search.fetchNextPage,
    handleSearchChange,
  };
}
