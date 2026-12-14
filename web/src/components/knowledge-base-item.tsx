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

import { DocumentParserType } from '@/constants/knowledge';
import {
  useFetchDatasetsByIds,
  useFetchKnowledgeList,
} from '@/hooks/use-knowledge-request';
import { IDataset } from '@/interfaces/database/dataset';
import { useBuildQueryVariableOptions } from '@/pages/agent/hooks/use-get-begin-query';
import { getEmbeddingBaseName } from '@/utils/llm-util';
import { useDebounce } from 'ahooks';
import { toLower } from 'lodash';
import { type ReactNode, useCallback, useMemo, useState } from 'react';
import { useFormContext, useWatch } from 'react-hook-form';
import { useTranslation } from 'react-i18next';
import { RAGFlowAvatar } from './ragflow-avatar';
import { RAGFlowFormItem } from './ragflow-form';
import { MultiSelect } from './ui/multi-select';

function buildQueryVariableOptionsByShowVariable(showVariable?: boolean) {
  return showVariable ? useBuildQueryVariableOptions : () => [];
}

function DatasetLabel({ text }: { text?: string | null }) {
  const label = text?.trim();
  if (!label) return null;

  return (
    <div className="text-xs px-3 p-1 bg-bg-card text-text-secondary rounded-lg border border-bg-card">
      {label}
    </div>
  );
}

interface DatasetWorkspaceScope {
  tenantId: string;
  sharedOnly: boolean;
  unavailableHint: string;
}

export function useDisableDifferenceEmbeddingDataset(
  name: string,
  canvasID?: string,
  emptyDatasetHint?: string,
  workspaceScope?: DatasetWorkspaceScope,
) {
  const form = useFormContext();
  const datasetId = useWatch({ name, control: form.control });
  const [searchString, setSearchString] = useState('');
  const debouncedSearchString = useDebounce(searchString, { wait: 500 });
  const workspaceTenantId = workspaceScope?.tenantId;
  const sharedOnly = workspaceScope?.sharedOnly;
  const workspaceUnavailableHint = workspaceScope?.unavailableHint;
  const {
    list: datasetListOrigin,
    loading,
    handleScroll,
    hasNextPage,
  } = useFetchKnowledgeList(
    false,
    debouncedSearchString,
    undefined,
    canvasID,
    workspaceTenantId,
  );
  const selectedDatasetIds = useMemo(
    () => (Array.isArray(datasetId) ? datasetId : []),
    [datasetId],
  );

  // The paginated list may not contain the selected datasets (unloaded
  // pages, filtered out by the search box), so resolve them by ID to echo
  // their names back in the form field. A dataset that has been deleted
  // comes back missing and its badge falls back to the raw id.
  const { data: selectedDatasets } = useFetchDatasetsByIds(
    selectedDatasetIds,
    canvasID,
  );

  const datasetList = useMemo(() => {
    return Array.from(
      new Map(
        [
          ...datasetListOrigin.filter(
            (dataset) =>
              workspaceTenantId === undefined ||
              dataset.tenant_id === workspaceTenantId,
          ),
          ...(selectedDatasets ?? []).filter((dataset) =>
            selectedDatasetIds.includes(dataset.id),
          ),
        ].map((dataset) => [dataset.id, dataset]),
      ).values(),
    );
  }, [
    datasetListOrigin,
    selectedDatasetIds,
    selectedDatasets,
    workspaceTenantId,
  ]);

  const isInScope = useCallback(
    (dataset: IDataset) =>
      workspaceTenantId === undefined ||
      (workspaceTenantId !== '' &&
        dataset.tenant_id === workspaceTenantId &&
        (!sharedOnly || dataset.permission === 'team')),
    [sharedOnly, workspaceTenantId],
  );

  // Datasets are mutually selectable when their embedding models resolve to
  // the same base model name, even if they use different provider instances
  // (e.g. "BAAI/bge-m3@renew@SILICONFLOW" vs "BAAI/bge-m3@COPY@SILICONFLOW").
  const selectedEmbedBaseName = useMemo(() => {
    const selectedIds =
      workspaceTenantId === undefined
        ? selectedDatasetIds.slice(0, 1)
        : selectedDatasetIds;
    const data = selectedIds
      .map((id) => datasetList.find((item) => item.id === id))
      .find((item) => item && isInScope(item));
    return getEmbeddingBaseName(
      data?.embedding_model_name || data?.embedding_model,
    );
  }, [datasetList, isInScope, selectedDatasetIds, workspaceTenantId]);

  const nextOptions = useMemo(() => {
    return datasetList.map((item: IDataset) => {
      const isEmpty = item.chunk_count === 0;
      const isOutsideScope = !isInScope(item);
      const hint = isOutsideScope
        ? workspaceUnavailableHint
        : isEmpty
          ? emptyDatasetHint
          : undefined;
      return {
        label: item.name,
        icon: () => (
          <RAGFlowAvatar
            className="size-4"
            avatar={item.avatar}
            name={item.name}
          />
        ),
        suffix: (
          <section
            className={
              hint ? 'flex flex-wrap items-center gap-2' : 'flex gap-2'
            }
          >
            {hint && (
              <span className="whitespace-normal break-words text-xs text-text-secondary">
                {hint}
              </span>
            )}
            <DatasetLabel text={item.nickname} />
            <DatasetLabel
              text={
                item.embedding_model_name
                  ? item.embedding_model_name
                  : item.embedding_model
              }
            />
          </section>
        ),
        value: item.id,
        shared: item.permission === 'team',
        disabled:
          isOutsideScope ||
          isEmpty ||
          item.chunk_method === DocumentParserType.Tag ||
          (selectedEmbedBaseName !== '' &&
            getEmbeddingBaseName(
              item.embedding_model_name || item.embedding_model,
            ) !== selectedEmbedBaseName),
      };
    });
  }, [
    datasetList,
    emptyDatasetHint,
    isInScope,
    selectedEmbedBaseName,
    workspaceUnavailableHint,
  ]);

  const handleSearchChange = useCallback((value: string) => {
    setSearchString(value);
  }, []);

  return {
    datasetOptions: nextOptions,
    handleSearchChange,
    loading,
    searchString,
    handleScroll,
    hasNextPage,
  };
}

export function KnowledgeBaseFormField({
  showVariable = false,
  name = 'dataset_ids',
  label,
  required = false,
  canvasID,
  emptyDatasetHint,
  workspaceScope,
}: {
  showVariable?: boolean;
  name?: string;
  label?: ReactNode;
  required?: boolean;
  canvasID?: string;
  emptyDatasetHint?: string;
  workspaceScope?: DatasetWorkspaceScope;
}) {
  const { t } = useTranslation();

  const {
    datasetOptions,
    handleSearchChange,
    loading,
    searchString,
    handleScroll,
    hasNextPage,
  } = useDisableDifferenceEmbeddingDataset(
    name,
    canvasID,
    emptyDatasetHint,
    workspaceScope,
  );

  const nextOptions = buildQueryVariableOptionsByShowVariable(showVariable)();

  const knowledgeOptions = datasetOptions;
  const groupByWorkspace = workspaceScope !== undefined;
  const options = useMemo(() => {
    if (showVariable) {
      return [
        {
          label: t('knowledgeDetails.dataset'),
          options: knowledgeOptions,
        },
        ...nextOptions.map((x) => {
          const groupLabel = (('label' in x
            ? x.label
            : 'title' in x
              ? x.title
              : '') ?? '') as ReactNode;

          return {
            ...x,
            label: groupLabel,
            options: x.options
              .filter((y) => toLower(y.type).includes('string'))
              .map((x) => ({
                ...x,
                label: x.label ?? x.value ?? '',
                value: x.value ?? '',
                icon: () => (
                  <RAGFlowAvatar
                    className="size-4 mr-2"
                    avatar={String(x.label ?? '')}
                    name={String(x.label ?? '')}
                  />
                ),
              })),
          };
        }),
      ];
    }

    if (groupByWorkspace) {
      return [
        {
          label: t('chat.personalKnowledgeBases', {
            defaultValue: 'Personal knowledge bases',
          }),
          options: knowledgeOptions.filter(({ shared }) => !shared),
        },
        {
          label: t('chat.workspaceKnowledgeBases', {
            defaultValue: 'Workspace knowledge bases',
          }),
          options: knowledgeOptions.filter(({ shared }) => shared),
        },
      ].filter((group) => group.options.length > 0);
    }

    return knowledgeOptions;
  }, [groupByWorkspace, knowledgeOptions, nextOptions, showVariable, t]);

  return (
    <RAGFlowFormItem
      name={name}
      tooltip={t('chat.knowledgeBasesTip')}
      required={required}
      label={label ?? t('chat.knowledgeBases')}
    >
      {(field) => (
        <MultiSelect
          data-testid="chat-datasets-combobox"
          options={options}
          onValueChange={field.onChange}
          placeholder={t('chat.knowledgeBasesPlaceholder')}
          variant="inverted"
          maxCount={100}
          defaultValue={field.value}
          showSelectAll={false}
          popoverTestId="datasets-options"
          optionTestIdPrefix="datasets"
          searchValue={searchString}
          onSearchChange={handleSearchChange}
          isSearching={loading}
          shouldFilter={false}
          onListScroll={hasNextPage ? handleScroll : undefined}
          {...field}
        />
      )}
    </RAGFlowFormItem>
  );
}
