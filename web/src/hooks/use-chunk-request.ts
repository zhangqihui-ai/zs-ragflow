/*
 *  Copyright 2026 The InfiniFlow Authors. All Rights Reserved.
 *
 *  Licensed under the Apache License, Version 2.0 (the "License");
 *  you may not use this file except in compliance with the License.
 *  You may obtain a copy of the License at
 *
 *      http://www.apache.org/licenses/LICENSE-2.0
 *
 *  Unless required by applicable law or agreed to in writing, software
 *  distributed under the License is distributed on an "AS IS" BASIS,
 *  WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
 *  See the License for the specific language governing permissions and
 *  limitations under the License.
 */

import { evictDocumentImage } from '@/components/image';
import message from '@/components/ui/message';
import { PaginationProps } from '@/interfaces/antd-compat';
import { ResponseGetType, ResponseType } from '@/interfaces/database/base';
import {
  ChunkDocType,
  ChunkLayout,
  IArtifactGraphRelation,
  IChunk,
  IKnowledgeFile,
  IParsedMarkdownDocument,
} from '@/interfaces/database/dataset';
import kbService, {
  getDocumentParsedMarkdown,
} from '@/services/knowledge-service';
import { isPdf } from '@/utils/document-util';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { useDebounce } from 'ahooks';
import chunk from 'lodash/chunk';
import { useCallback, useState } from 'react';
import { useTranslation } from 'react-i18next';
import {
  useGetPaginationWithRouter,
  useHandleSearchChange,
} from './logic-hooks';
import {
  useGetKnowledgeSearchParams,
  useSetPaginationParams,
} from './route-hook';

export interface IChunkListResult {
  searchString?: string;
  handleInputChange?: React.ChangeEventHandler<HTMLInputElement>;
  pagination: PaginationProps;
  setPagination?: (pagination: { page: number; pageSize?: number }) => void;
  available: number | undefined;
  handleSetAvailable: (available: number | undefined) => void;
  layoutCounts?: Partial<Record<ChunkLayout, number>>;
  layoutCountsError?: boolean;
  locations?: IChunkLocation[];
  documentLocations?: IChunkLocation[];
  clearFilters: () => void;
  locationsLoading?: boolean;
  locationsError?: boolean;
  isPlaceholderData?: boolean;
  listError?: boolean;
  dataUpdatedAt?: number; // Timestamp when data was last updated - useful for cache busting
}

export type IChunkLocation = Pick<
  IChunk,
  'chunk_id' | 'positions' | 'doc_type_kwd'
>;

const ChunkKeys = {
  lists: () => ['fetchChunkList'] as const,
  list: (filters: object, page: number, size: number) =>
    [...ChunkKeys.lists(), filters, page, size] as const,
  locations: (filters: object) =>
    [...ChunkKeys.lists(), filters, 'locations'] as const,
  layoutCounts: (filters: object) =>
    [...ChunkKeys.lists(), filters, 'layout_counts'] as const,
  parsedMarkdown: (docId: string) =>
    ['fetchDocumentParsedMarkdown', docId] as const,
};

export const useDeleteChunk = () => {
  const queryClient = useQueryClient();
  const { setPaginationParams } = useSetPaginationParams();
  const { knowledgeId } = useGetKnowledgeSearchParams();
  const {
    data,
    isPending: loading,
    mutateAsync,
  } = useMutation({
    mutationKey: ['deleteChunk'],
    mutationFn: async (params: { chunkIds: string[]; doc_id: string }) => {
      const { data } = await kbService.rmChunk({
        ...params,
        kb_id: knowledgeId,
      });
      if (data.code === 0) {
        setPaginationParams(1);
        queryClient.invalidateQueries({ queryKey: ChunkKeys.lists() });
      }
      return data?.code;
    },
  });

  return { data, loading, deleteChunk: mutateAsync };
};

export const useCreateChunk = () => {
  const { t } = useTranslation();
  const queryClient = useQueryClient();
  const { knowledgeId } = useGetKnowledgeSearchParams();

  const {
    data,
    isPending: loading,
    mutateAsync,
  } = useMutation({
    mutationKey: ['createChunk'],
    mutationFn: async (payload: any) => {
      let service = kbService.createChunk;
      if (payload.chunk_id) {
        service = kbService.setChunk;
      }
      const { data } = await service({
        ...payload,
        kb_id: payload.kb_id || knowledgeId,
      });
      if (data.code === 0) {
        message.success(t('message.created'));
        const updatedChunkId = payload.chunk_id || payload.id;
        const updatedDatasetId = payload.kb_id || knowledgeId;
        if (payload.image_base64 && updatedChunkId && updatedDatasetId) {
          // The UI renders a chunk image under the backend's img_id,
          // `<dataset_id>-<chunk_id>` (see the Go/Python chunk APIs). That id
          // survives an image replacement, so it is the cache entry to drop.
          evictDocumentImage(
            `${updatedDatasetId}-${updatedChunkId}`,
            payload.doc_id || payload.document_id,
          );
        }
        setTimeout(() => {
          queryClient.invalidateQueries({ queryKey: ChunkKeys.lists() });
        }, 1000); // Delay to ensure the list is updated
      }
      return data?.code;
    },
  });

  return { data, loading, createChunk: mutateAsync };
};

export const useFetchChunk = (
  chunkId?: string,
  documentId?: string,
): ResponseType<any> => {
  const { knowledgeId } = useGetKnowledgeSearchParams();
  const { data } = useQuery({
    queryKey: ['fetchChunk', knowledgeId, documentId, chunkId],
    enabled: !!chunkId && !!documentId && !!knowledgeId,
    initialData: {},
    gcTime: 0,
    queryFn: async () => {
      const data = await kbService.getChunk({
        kb_id: knowledgeId,
        doc_id: documentId,
        chunk_id: chunkId,
      });

      return data;
    },
  });

  return data;
};

export function useFetchGraphRelationSources(
  datasetId: string,
  relation: IArtifactGraphRelation,
) {
  const chunkIds = relation.source_chunk_ids ?? [];
  const documentIds = relation.source_doc_ids ?? [];
  return useQuery({
    queryKey: ['graphRelationSources', datasetId, documentIds, chunkIds],
    enabled: Boolean(datasetId && documentIds.length && chunkIds.length),
    queryFn: async () => {
      const batches = chunk(chunkIds, 50);
      const results = await Promise.all(
        documentIds.flatMap((documentId) =>
          batches.map(async (ids) => {
            const { data } = await kbService.chunkList({
              kb_id: datasetId,
              doc_id: documentId,
              chunk_ids: ids.join(','),
              page_size: ids.length,
              available_int: 1,
            });
            if (data?.code !== 0)
              throw new Error('Could not load relation sources');
            const chunks: IChunk[] = data.data?.chunks ?? [];
            return chunks.map((entry) => ({
              ...entry,
              doc_name: entry.doc_name || data.data?.doc?.name,
            }));
          }),
        ),
      );
      return results.flat();
    },
  });
}

export const useFetchNextChunkList = (
  enabled = true,
  options?: {
    chunkIds?: string[];
    focusChunkId?: string;
    chunkType?: ChunkDocType;
    layouts?: ChunkLayout[];
    loadLayouts?: boolean;
    locations?: boolean;
  },
): ResponseGetType<{
  data: IChunk[];
  total: number;
  documentInfo: IKnowledgeFile;
  typeCounts?: Record<string, number>;
}> &
  IChunkListResult => {
  const focusChunkId = options?.focusChunkId;
  const chunkIds = focusChunkId
    ? [focusChunkId]
    : options?.chunkIds?.slice(0, 100);
  const { pagination, setPagination } = useGetPaginationWithRouter();
  const { documentId, knowledgeId } = useGetKnowledgeSearchParams();
  const { searchString, handleInputChange, setSearchString } =
    useHandleSearchChange();
  const [available, setAvailable] = useState<number | undefined>();
  const debouncedSearchString = useDebounce(searchString, { wait: 500 });
  const page = focusChunkId ? 1 : pagination.current;
  const keywords =
    focusChunkId || !searchString
      ? undefined
      : debouncedSearchString || undefined;
  const filters = {
    kb_id: knowledgeId,
    doc_id: documentId,
    keywords,
    available_int: focusChunkId ? undefined : available,
    chunk_ids: chunkIds?.join(',') || undefined,
    chunk_type: focusChunkId ? undefined : options?.chunkType,
    layout_types: focusChunkId
      ? undefined
      : options?.layouts?.join(',') || undefined,
  };
  const {
    data = {
      data: [] as IChunk[],
      total: 0,
      documentInfo: {} as IKnowledgeFile,
      typeCounts: undefined as Record<string, number> | undefined,
    },
    isFetching: loading,
    isPlaceholderData,
    isError: listError,
    dataUpdatedAt,
  } = useQuery({
    queryKey: ChunkKeys.list(filters, page, pagination.pageSize),
    placeholderData: (previousData: any) =>
      previousData ?? { data: [], total: 0, documentInfo: {} }, // https://github.com/TanStack/query/issues/8183
    gcTime: 0,
    enabled: enabled && !!knowledgeId && !!documentId,
    queryFn: async ({ signal }) => {
      const { data } = await kbService.chunkList({
        ...filters,
        include_type_counts:
          options?.locations && !focusChunkId ? true : undefined,
        signal,
        page,
        size: Math.min(pagination.pageSize, 100),
      });
      if (data.code === 0) {
        const res = data.data;
        return {
          data: res.chunks,
          total: res.total,
          documentInfo: res.doc,
          typeCounts: res.type_counts,
        };
      }

      throw new Error(data.message);
    },
  });

  const countFilters = { ...filters, layout_types: undefined };
  const layoutQuery = useQuery<Partial<Record<ChunkLayout, number>>>({
    queryKey: ChunkKeys.layoutCounts(countFilters),
    enabled: Boolean(
      enabled &&
      options?.loadLayouts &&
      !focusChunkId &&
      knowledgeId &&
      documentId,
    ),
    staleTime: 60000,
    retry: false,
    queryFn: async ({ signal }) => {
      const { data } = await kbService.chunkList({
        ...countFilters,
        view: 'layout_counts',
        signal,
      });
      if (data.code !== 0) throw new Error(data.message);
      return data.data.layout_counts ?? {};
    },
  });
  const canLocate = Boolean(
    enabled &&
    options?.locations &&
    !focusChunkId &&
    (isPdf(data.documentInfo?.name) || data.documentInfo?.type === 'pdf'),
  );
  const needsIndex = canLocate && data.total > pagination.pageSize;
  const locations = useChunkLocations(
    filters,
    needsIndex && !isPlaceholderData,
  );
  // Keep document offsets separate from search ranking. Citation and
  // Artifact scopes stay restricted to their own source IDs.
  const filtered =
    canLocate &&
    !filters.chunk_ids &&
    !!(
      keywords ||
      filters.chunk_type ||
      filters.layout_types ||
      available !== undefined
    );
  const documentLocations = useChunkLocations(
    { kb_id: knowledgeId, doc_id: documentId },
    filtered && !isPlaceholderData,
  );
  const clearFilters = useCallback(() => {
    setSearchString('');
    setAvailable(undefined);
  }, [setSearchString]);

  const handleSetAvailable = useCallback(
    (a: number | undefined) => {
      setPagination({ page: 1 });
      setAvailable(a);
    },
    [setAvailable, setPagination],
  );

  return {
    data,
    loading,
    pagination,
    setPagination,
    searchString,
    handleInputChange,
    isPlaceholderData,
    listError,
    clearFilters,
    layoutCounts: layoutQuery.data,
    layoutCountsError: layoutQuery.isError,
    locations: needsIndex ? locations.data : undefined,
    documentLocations:
      filtered && (!needsIndex || locations.data)
        ? documentLocations.data
        : undefined,
    locationsLoading:
      (needsIndex && locations.isPending) ||
      (filtered && documentLocations.isPending),
    locationsError:
      (needsIndex && locations.isError) ||
      (filtered && documentLocations.isError),
    available,
    handleSetAvailable,
    dataUpdatedAt,
  };
};

const LocationsBatchSize = 500;
const MaxLocationsChunks = 5000;
const LocationsConcurrency = 4;

function useChunkLocations(filters: object, enabled: boolean) {
  return useQuery({
    queryKey: ChunkKeys.locations(filters),
    enabled,
    retry: false,
    staleTime: 60_000,
    gcTime: 0,
    queryFn: async ({ signal }) => {
      const fetchBatch = async (page: number) => {
        signal.throwIfAborted();
        const { data: response } = await kbService.chunkList({
          ...filters,
          page,
          size: LocationsBatchSize,
          view: 'locations',
          signal,
        });
        if (response.code !== 0) throw new Error(response.message);
        return response.data as { chunks: IChunkLocation[]; total: number };
      };

      const first = await fetchBatch(1);
      const total = Math.min(first.total, MaxLocationsChunks);
      if (first.chunks.length >= total) return first.chunks;
      if (first.chunks.length < LocationsBatchSize) {
        throw new Error('Incomplete chunk locations');
      }

      const lastPage = Math.ceil(total / LocationsBatchSize);
      const result: IChunkLocation[] = [...first.chunks];
      for (let start = 2; start <= lastPage; start += LocationsConcurrency) {
        const pages: number[] = [];
        for (
          let p = start;
          p < start + LocationsConcurrency && p <= lastPage;
          p++
        ) {
          pages.push(p);
        }
        const batches = await Promise.all(pages.map(fetchBatch));
        for (const batch of batches) {
          result.push(...batch.chunks);
        }
      }
      return result;
    },
  });
}

export const useSwitchChunk = () => {
  const queryClient = useQueryClient();
  const { t } = useTranslation();
  const { knowledgeId } = useGetKnowledgeSearchParams();
  const {
    data,
    isPending: loading,
    mutateAsync,
  } = useMutation({
    mutationKey: ['switchChunk'],
    mutationFn: async (params: {
      chunk_ids?: string[];
      available_int?: number;
      doc_id: string;
    }) => {
      const { data } = await kbService.switchChunk({
        ...params,
        kb_id: knowledgeId,
      });
      if (data.code === 0) {
        await queryClient.invalidateQueries({ queryKey: ChunkKeys.lists() });
        message.success(t('message.modified'));
      }
      return data?.code;
    },
  });

  return { data, loading, switchChunk: mutateAsync };
};

export const useFetchDocumentParsedMarkdown = (
  docId: string,
  enabled: boolean,
) => {
  return useQuery<IParsedMarkdownDocument>({
    queryKey: ChunkKeys.parsedMarkdown(docId),
    enabled: Boolean(docId) && enabled,
    staleTime: 60_000,
    retry: 1,
    queryFn: async () => {
      const { data } = await getDocumentParsedMarkdown(docId);
      if (data?.code !== 0) {
        throw new Error(data?.message || 'Failed to load parsed markdown');
      }
      return (data.data ?? { available: false }) as IParsedMarkdownDocument;
    },
  });
};
