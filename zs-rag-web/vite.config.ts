import { extractionWorkspace } from "./extraction-plugin";
import { pipelineModels } from "./pipeline-model-plugin";
import { platformMessage } from "./src/platform-message";
import react from "@vitejs/plugin-react";
import { createRequire } from "node:module";
import { resolve } from "node:path";
import { fileURLToPath } from "node:url";
import { defineConfig, loadEnv, transformWithEsbuild, type Plugin } from "vite";

const root = fileURLToPath(new URL(".", import.meta.url));
const original = resolve(root, "../web");
const requireOriginal = createRequire(resolve(original, "package.json"));

function platformMessages(): Plugin {
  const shared = resolve(original, "src") + "/";
  const displayFiles = new Set([
    "components/embed-dialog/index.tsx",
    "components/api-service/chat-overview-modal/backend-service-api.tsx",
    "pages/skills/components/upload-modal.tsx",
    "pages/user-setting/data-source/constant/jira-constant.tsx",
  ]);
  return {
    name: "zs-platform-messages",
    enforce: "pre",
    transform(source, id) {
      if (!id.startsWith(shared)) return;
      const file = id.slice(shared.length).split("?")[0];
      if (file.startsWith("locales/") || displayFiles.has(file)) {
        return platformMessage(source);
      }
      if (file === "utils/next-request.ts") {
        const messages = resolve(root, "src/platform-message.ts");
        return (
          `import { platformMessage } from ${JSON.stringify(messages)};\n` +
          source.replace(/(?:error\?\.response\?\.)?data\?\.message/g, 'platformMessage($& ?? "")')
        );
      }
    },
  };
}

function settingsRoutes(): Plugin {
  const file = resolve(original, "src/routes.tsx");
  return {
    name: "settings-route-constants",
    enforce: "pre",
    transform(source, id) {
      if (id !== file) return;
      const start = source.indexOf("export enum Routes {");
      const end = source.indexOf("\n}", start);
      if (start < 0 || end < 0) throw new Error("Could not load original route constants");
      // The settings components need route names, while their router is provided by the settings entry.
      return source.slice(start, end + 2);
    },
  };
}

// PDF.js 2.16 checks the last page before resolving getDocument. Walking
// every preceding leaf for a flat page tree defeats range loading.
async function chunkPdfWorker(source: string) {
  const walk = "for (let last = kids.length - 1; last >= 0; last--) {";
  const start = source.indexOf("async getPageDict(pageIndex)");
  const index = source.indexOf(walk, start);
  if (start < 0 || index < 0 || index > source.indexOf("nodesToVisit.push(kids[last])", start)) {
    throw new Error("Review PDF.js page tree traversal for the chunk preview worker");
  }
  const lookup = `
    if (count === kids.length && pageIndex > currentPageIndex) {
      const ref = kids[pageIndex - currentPageIndex];
      if (ref instanceof _primitives.Ref && !visitedNodes.has(ref)) {
        const leaf = await xref.fetchAsync(ref);
        if (leaf instanceof _primitives.Dict &&
            _primitives.isName(leaf.getRaw("Type"), "Page") && !leaf.has("Kids") &&
            leaf.getRaw("Parent")?.toString() === objId) {
          pageKidsCountCache.put(ref, 1);
          pageIndexCache.put(ref, pageIndex);
          return [leaf, ref];
        }
      }
    }
  `;
  const code = source.slice(0, index) + lookup + source.slice(index);
  const result = await transformWithEsbuild(code, "chunk-pdf.worker.js", {
    minify: true,
    sourcemap: false,
    legalComments: "inline",
  });
  return source.slice(0, source.indexOf("*/") + 2) + "\n" + result.code;
}

function workspaceLoading(): Plugin {
  const artifactLoading = resolve(original, "src/pages/dataset/compilation/loading-card.tsx");
  const wikiDetail = resolve(
    original,
    "src/pages/dataset/compilation/wiki-detail-editor-panel.tsx",
  );
  const documentTable = resolve(original, "src/pages/dataset/dataset/dataset-table.tsx");
  const chunkPdf = resolve(
    original,
    "src/pages/chunk/parsed-result/add-knowledge/components/knowledge-chunk/components/document-view-switch/pdf.tsx",
  );
  const chunkRepresentation = resolve(original, "src/pages/chunk/representation/index.tsx");
  return {
    name: "workspace-loading",
    enforce: "pre",
    transform(source, id) {
      if (id === artifactLoading)
        return "export function CompilationLoadingCard() { return null; }";
      if (id === wikiDetail) {
        return source
          .replace("import { Spin } from '@/components/ui/spin';\n", "")
          .replace(
            /\{loading && !displayedContent \? \([\s\S]*?\) : \(/,
            "{loading && !displayedContent ? null : (",
          );
      }
      if (id === documentTable) {
        return source
          .replace("  documents,\n  pagination,", "  documents,\n  loading,\n  pagination,")
          .replace(") : (\n            <TableRow>", ") : !loading && (\n            <TableRow>");
      }
      if (id === chunkPdf) {
        return source
          .replace(
            "'@/components/document-preview/pdf-preview'",
            JSON.stringify(resolve(root, "src/settings/chunk-pdf-document.tsx")),
          )
          .replace("  useLayoutEffect,\n", "")
          .replace("useLayoutEffect(() => {", "useEffect(() => {");
      }
      if (id === chunkRepresentation) {
        return source
          .replace("import { SkeletonCard } from '@/components/skeleton-card';\n", "")
          .replace('      {loading && !data && <SkeletonCard className="mt-6" />}\n', "");
      }
    },
  };
}

function datasetSettings(): Plugin {
  const visibility = JSON.stringify(resolve(root, "src/settings/configuration-visibility.tsx"));
  const pickers = JSON.stringify(resolve(root, "src/settings/dataset-pickers.tsx"));
  const setting = resolve(original, "src/pages/dataset/setting");
  const parser = resolve(original, "src/pages/agent/form/parser-form");
  return {
    name: "dataset-settings",
    enforce: "pre",
    transform(source, id) {
      if (id === resolve(setting, "index.tsx")) {
        return (
          "import { configurationPayload } from " +
          visibility +
          ";\n" +
          source
            .replace("language: 'English'", "language: 'Chinese'")
            .replace(
              "workspaceName={knowledgeDetails.workspace_name}",
              "dataset={knowledgeDetails}",
            )
            .replace(
              "const result = await handleSave(data);",
              `const payload = configurationPayload(data, knowledgeDetails);
            if (payload.permission === 'department' && !payload.department_ids?.length) {
              form.setError('permission', { message: '请至少选择一个共享部门。' });
              return;
            }
            const result = await handleSave(payload);`,
            )
            .replace(
              "[form, handleSave, knowledgeDetails.document_count,",
              "[form, handleSave, knowledgeDetails,",
            )
            .replace(
              "import { ParserTreeSelect } from '@/components/parser-tree-select';",
              "import { ConfigurationParser as ParserTreeSelect } from " + pickers + ";",
            )
        );
      }
      // Keep the existing embedding compatibility check and rollback in EmbeddingSelect.
      if (id === resolve(setting, "embedding-select.tsx")) {
        return source
          .replace("  field,", "  Select = ModelTreeSelect,\n  field,")
          .replace("<ModelTreeSelect", "<Select");
      }
      if (id === resolve(setting, "embedding-model-form-field.tsx")) {
        return (
          "import { ConfigurationEmbedding } from " +
          pickers +
          ";\n" +
          source.replace("<EmbeddingSelect", "<EmbeddingSelect Select={ConfigurationEmbedding}")
        );
      }
      if (id === resolve(setting, "form-schema.ts")) {
        return source.replace(
          "permission: z.string().optional(),",
          "permission: z.string().optional(), department_ids: z.array(z.string()).optional(),",
        );
      }
      if (id === resolve(setting, "hooks.ts")) {
        return source
          .replace("        'language',\n", "")
          .replace(
            "      connectors: sourceData,",
            "      department_ids: knowledgeDetails.department_ids ?? [],\n      connectors: sourceData,",
          )
          .replace(
            "      embedding_model: knowledgeDetails.embedding_model,",
            "      language: knowledgeDetails.language?.trim() || 'Chinese',\n      embedding_model: knowledgeDetails.embedding_model,",
          );
      }
      if (id === resolve(setting, "general-form.tsx")) {
        return source
          .replace("label: x,", "label: x === 'Chinese' ? '中文' : x,")
          .replace(
            "import { PermissionFormField } from './permission-form-field';",
            "import { ConfigurationVisibility } from " + visibility + ";",
          )
          .replace("{ workspaceName }: { workspaceName?: string }", "{ dataset }")
          .replace(
            "<PermissionFormField workspaceName={workspaceName} />",
            "<ConfigurationVisibility dataset={dataset} form={form} />",
          );
      }
      if (id === resolve(setting, "parser-config.ts")) {
        return source
          .replace("import { Languages } from '@/components/cross-language-form-field';\n", "")
          .replace("next.lang = Languages[0];", "next.lang = 'Chinese';");
      }
      if (id === resolve(parser, "use-set-initial-language.ts")) {
        return (
          "import { useMatch } from 'react-router';\n" +
          source
            .replace(
              "  const form = useFormContext();",
              "  const form = useFormContext();\n  const defaultLanguage = useMatch('/dataset/configuration/:id') ? 'Chinese' : Languages[0];",
            )
            .replace("prefix), Languages[0],", "prefix), defaultLanguage,")
            .replace(
              "[form, lang, languageShown, prefix]",
              "[form, lang, languageShown, prefix, defaultLanguage]",
            )
        );
      }
      if (id === resolve(parser, "common-form-fields.tsx")) {
        return (
          "import { useMatch } from 'react-router';\n" +
          source
            .replace(
              "  const crossLanguageOptions = useCrossLanguageOptions();",
              "  const crossLanguageOptions = useCrossLanguageOptions();\n  const inDatasetSettings = useMatch('/dataset/configuration/:id');",
            )
            .replace(
              "options={crossLanguageOptions}",
              "options={inDatasetSettings ? crossLanguageOptions.map((option) => option.value === 'Chinese' ? { ...option, label: '中文' } : option) : crossLanguageOptions}",
            )
        );
      }
    },
  };
}

function chatAssistantAvatar(): Plugin {
  const singleChat = resolve(original, "src/pages/next-chats/chat/chat-box/single-chat-box.tsx");
  const multipleChat = resolve(
    original,
    "src/pages/next-chats/chat/chat-box/next-multiple-chat-box.tsx",
  );
  const sharedChat = resolve(original, "src/pages/next-chats/share/index.tsx");
  const messageItem = resolve(original, "src/components/message-item/index.tsx");
  const accountAvatar = resolve(root, "src/account-avatar.tsx");
  const profileHook = resolve(original, "src/pages/user-setting/profile/hooks/use-profile.ts");
  const workflowChat = resolve(original, "src/pages/agent/chat/box.tsx");
  const workflowMessageItem = resolve(original, "src/components/next-message-item/index.tsx");
  const avatarPath = "/zs-assistant-avatar.png";
  const assistantAvatar = `avatarDialog="${avatarPath}"`;
  const brandedAvatar = `) : avatarDialog === '${avatarPath}' ? (
              <span className="chat-assistant-brand">
                <RAGFlowAvatar className="size-10 chat-assistant-icon" avatar={avatarDialog} isPerson />
                <span>Zs Bot</span>
              </span>
            ) :`;
  return {
    name: "chat-assistant-avatar",
    enforce: "pre",
    transform(source, id) {
      if (id === messageItem) {
        return (
          `import { AccountAvatar, type AccountProfile } from ${JSON.stringify(accountAvatar)};\n` +
          source
            .replace(
              "  nickname?: string;",
              "  nickname?: string;\n  accountProfile?: AccountProfile;",
            )
            .replace("  nickname,", "  nickname,\n  accountProfile,")
            .replace(
              "item.role === MessageType.User ? (\n              <RAGFlowAvatar",
              "item.role === MessageType.User ? accountProfile ? (\n              <AccountAvatar profile={accountProfile.id ? accountProfile : undefined} inMessage />\n            ) : (\n              <RAGFlowAvatar",
            )
            .replace(") : avatarDialog ? (", `${brandedAvatar} avatarDialog ? (`)
        );
      }
      if (id === profileHook) {
        return source.replace(
          "    saveSetting({ avatar });",
          `    void saveSetting({ avatar }).then((code) => {
      if (code === 0) {
        window.parent.postMessage({ type: 'zs-account-profile-updated' }, location.origin);
      }
    }).catch(() => {});`,
        );
      }
      if (id === workflowMessageItem) {
        return source.replace(
          ") : avatarDialog || agentName ? (",
          `${brandedAvatar} avatarDialog || agentName ? (`,
        );
      }
      if (id === workflowChat) {
        return source
          .replace(
            "const { data: canvasInfo, refetch } = useFetchAgent();",
            "const { refetch } = useFetchAgent();",
          )
          .replace("avatarDialog={canvasInfo.avatar}", assistantAvatar);
      }
      if (id === sharedChat) {
        return source
          .replace("  const avatarDialogSrc = chatInfo.avatar;\n", "")
          .replace("avatarDialog={avatarDialogSrc}", assistantAvatar);
      }
      if (id === singleChat || id === multipleChat) {
        const updated = source
          .replace("nickname={userInfo.nickname}", "accountProfile={userInfo}")
          .replace(/^\s*avatar=\{userInfo.avatar\}\n/m, "\n")
          .replace("avatarDialog={currentDialog.icon}", assistantAvatar);
        return id === multipleChat
          ? updated
          : updated
              .replace("useFetchChat, useGetChatSearchParams", "useGetChatSearchParams")
              .replace("  const { data: currentDialog } = useFetchChat();\n", "");
      }
    },
  };
}

function compilationWorkspace(): Plugin {
  const file = resolve(original, "src/hooks/use-agent-request.ts");
  const userSettingRequest = resolve(original, "src/hooks/use-user-setting-request.tsx");
  const agents = resolve(original, "src/pages/agents/index.tsx");
  const agentTabGroup = resolve(original, "src/pages/agents/agent-tab-group.tsx");
  const agentTabHook = resolve(original, "src/pages/agents/hooks/use-agent-tab.ts");
  const navigateHooks = resolve(original, "src/hooks/logic-hooks/navigate-hooks.ts");
  const builtinSection = resolve(original, "src/pages/agents/builtin-pipeline-section.tsx");
  const compilerGroups = resolve(original, "src/hooks/use-compilation-template-group-request.ts");
  const compilationCard = resolve(original, "src/pages/agents/compilation-template-card.tsx");
  const compilationAppearance = resolve(root, "src/settings/compilation-appearance.tsx");
  const agentCard = resolve(original, "src/pages/agents/agent-card.tsx");
  const homeCard = resolve(original, "src/components/home-card.tsx");
  const builtinPipelineCard = resolve(original, "src/pages/agents/builtin-pipeline-card.tsx");
  const builtinCompilationSection = resolve(root, "src/settings/builtin-compilation-section.tsx");
  const compilationFormField = resolve(
    original,
    "src/components/compilation-template-form-field.tsx",
  );
  const pipelineCompilationForm = resolve(
    original,
    "src/pages/agent/form/compilation-form/index.tsx",
  );
  const pipelineCompilationSelect = resolve(root, "src/settings/pipeline-compilation-select.tsx");
  const chats = resolve(original, "src/pages/next-chats/index.tsx");
  const chatGroups = resolve(root, "src/settings/chat-groups.tsx");
  const searches = resolve(original, "src/pages/next-searches/index.tsx");
  const searchRequests = resolve(original, "src/pages/next-searches/hooks.ts");
  const filter = resolve(root, "src/settings/compilation-filter.tsx");
  const pipelineFilter = resolve(root, "src/settings/pipeline-owner-filter.tsx");
  const editor = resolve(
    original,
    "src/pages/user-setting/compilation-templates/edit-next/index.tsx",
  );
  const groupEditor = resolve(original, "src/components/compilation-template-group/index.tsx");
  const groupEditorHook = resolve(
    original,
    "src/components/compilation-template-group/hooks/use-edit-next-compilation-template-group.ts",
  );
  const templateConfiguration = resolve(
    original,
    "src/components/compilation-template-group/components/template-configuration.tsx",
  );
  const artifacts = resolve(original, "src/pages/dataset/compilation/index.tsx");
  const artifactTypes = resolve(root, "src/settings/artifact-types.tsx");
  const routes = resolve(root, "src/library-routes.ts");
  return {
    name: "compilation-workspace",
    enforce: "pre",
    transform(source, id) {
      if (id === groupEditor) {
        return source
          .replace(
            "const SelectedTemplateIndex = 0;",
            `import type { ICompilationTemplateBuiltin } from '@/interfaces/database/compilation-template';
import { transformTemplateToPayload } from './utils';

type BuiltinDefaultEditorOptions = {
  template: ICompilationTemplateBuiltin;
  name: string;
  editable: boolean;
  pending: boolean;
  save: (values: ReturnType<typeof transformTemplateToPayload>) => void;
  restore: () => void;
};

const SelectedTemplateIndex = 0;`,
          )
          .replace(
            "  cancelText: string;",
            "  cancelText: string;\n  builtinDefault?: BuiltinDefaultEditorOptions;",
          )
          .replace("  cancelText,", "  cancelText,\n  builtinDefault,")
          .replace(
            "  const { form, kindOptions, builtins, onSubmit, isLoading } =\n    useEditNextCompilationTemplateGroup({ id, onSuccess });",
            `  const template = builtinDefault?.template;
  const name = builtinDefault?.name;
  const builtinDetail = useMemo(() => template && name ? {
    id: template.id,
    name,
    templates: [{ ...template, name }],
  } : undefined, [template, name]);
  const { form, kindOptions, builtins, onSubmit, isLoading } =
    useEditNextCompilationTemplateGroup({ id, onSuccess, builtinDetail });`,
          )
          .replace(
            "    () => form.handleSubmit(onSubmit),\n    [form, onSubmit],",
            `    () => form.handleSubmit(builtinDefault ? (values) => {
      if (builtinDefault.editable && !builtinDefault.pending) {
        builtinDefault.save(transformTemplateToPayload(values.templates[0]));
      }
    } : onSubmit),
    [form, onSubmit, builtinDefault],`,
          )
          .replace(
            "          kindOptions={kindOptions}",
            "          kindOptions={kindOptions}\n          lockedIdentity={Boolean(builtinDefault)}\n          readOnly={builtinDefault?.editable === false}",
          )
          .replace(
            '          <Button type="button" variant="outline" onClick={onCancel}>',
            `          {builtinDefault?.editable && (
            <Button type="button" variant="outline" disabled={builtinDefault.pending} onClick={builtinDefault.restore}>
              恢复系统默认
            </Button>
          )}
          <Button type="button" variant="outline" disabled={builtinDefault?.pending} onClick={onCancel}>`,
          )
          .replace(
            "<Button data-creation-action={!id} type=\"submit\" loading={isLoading}>\n            {t('common.save')}\n          </Button>",
            `{builtinDefault ? builtinDefault.editable && (
            <Button type="submit" className="builtin-compilation-save" loading={builtinDefault.pending}>
              {t('common.save')}
            </Button>
          ) : (
            <Button data-creation-action={!id} type="submit" loading={isLoading}>
              {t('common.save')}
            </Button>
          )}`,
          );
      }
      if (id === groupEditorHook) {
        return source
          .replace(
            "  id?: string;",
            "  id?: string;\n  builtinDetail?: import('@/interfaces/database/compilation-template').ICompilationTemplateGroup;",
          )
          .replace("  onSuccess,\n}:", "  onSuccess,\n  builtinDetail,\n}:")
          .replace(
            "useCompilationTemplateGroupForm({ detail })",
            "useCompilationTemplateGroupForm({ detail: builtinDetail ?? detail })",
          );
      }
      if (id === templateConfiguration) {
        return source
          .replace(
            "  children?: ReactNode;",
            "  children?: ReactNode;\n  lockedIdentity?: boolean;\n  readOnly?: boolean;",
          )
          .replace("  children,\n}:", "  children,\n  lockedIdentity,\n  readOnly,\n}:")
          .replace(
            '<div className="max-w-4xl mx-auto space-y-6">',
            '<fieldset disabled={readOnly} className="min-w-0 max-w-4xl mx-auto space-y-6">',
          )
          .replace(
            "          {children}\n        </div>",
            "          {children}\n        </fieldset>",
          )
          .replace(
            "<Input placeholder={t('common.namePlaceholder')} />",
            "<Input readOnly={lockedIdentity} placeholder={t('common.namePlaceholder')} />",
          )
          .replace(
            "disabled={field.disabled}\n                options={availableKindOptions}",
            "disabled={lockedIdentity || field.disabled}\n                options={availableKindOptions}",
          );
      }
      if (id === pipelineCompilationForm) {
        return source
          .replace(
            "import { useOwnerTenantId } from '../../context';",
            "import { useCanvasReadonly, useOwnerTenantId } from '../../context';",
          )
          .replace(
            "  const ownerTenantId = useOwnerTenantId();",
            "  const ownerTenantId = useOwnerTenantId();\n  const readOnly = useCanvasReadonly();",
          )
          .replace(
            'name="compilation_template_group_id"',
            'name="compilation_template_group_id"\n          builtinSelectionKey={readOnly ? undefined : node?.id}',
          );
      }
      if (id === compilationFormField) {
        return (
          `import { PipelineCompilationSelect } from ${JSON.stringify(pipelineCompilationSelect)};\n` +
          source
            .replace(
              "  horizontal?: boolean;",
              "  horizontal?: boolean;\n  builtinSelectionKey?: string;",
            )
            .replace("  horizontal,\n  name", "  horizontal,\n  builtinSelectionKey,\n  name")
            .replace(
              "  const { t } = useTranslation();",
              "  const { t } = useTranslation();\n  const TemplateSelect = builtinSelectionKey === undefined ? SelectWithSearch : PipelineCompilationSelect;",
            )
            .replace(
              "<SelectWithSearch\n            value=",
              "<TemplateSelect\n            key={builtinSelectionKey}\n            {...(builtinSelectionKey === undefined ? {} : { ownerTenantId })}\n            value=",
            )
        );
      }
      if (id === artifacts) {
        return (
          `import { ArtifactTypes, artifactTypeLabel, useArtifactViews } from ${JSON.stringify(artifactTypes)};\n` +
          source
            .replace(
              "import { useCallback, useMemo, useState } from 'react';",
              "import { useMemo } from 'react';",
            )
            .replace(
              "const [viewMode, setViewMode] = useState<ViewMode>(ViewMode.LlmWiki);",
              "const { availableModes, viewMode, selectView } = useArtifactViews();",
            )
            .replace(
              "  const handleViewModeChange = useCallback((value: string) => {\n    setViewMode(value as ViewMode);\n  }, []);\n\n",
              "",
            )
            .replace(
              "label: t(ViewModeLabelKeyMap[mode]),",
              "label: artifactTypeLabel(mode) ?? t(ViewModeLabelKeyMap[mode]),",
            )
            .replace("onChange={handleViewModeChange}", "onChange={selectView}")
            .replace(
              "          <SelectWithSearch",
              "          <ArtifactTypes modes={availableModes} value={viewMode} onChange={selectView} />\n          <SelectWithSearch",
            )
        );
      }
      if (id === searches) {
        return (
          `import { SearchOwnerFilter } from ${JSON.stringify(pipelineFilter)};\n` +
          source
            .replace(
              "icon=\"searches\"\n              title={t('searchApps')}",
              "leftPanel={<SearchOwnerFilter />}",
            )
            .replace(
              "list?.data?.search_apps?.length || searchString ?",
              "list?.data?.search_apps?.length || searchString || searchUrl.has('search_owner') ?",
            )
            .replace(
              'data-testid="search-list"\n        >\n          <EmptyAppCard',
              'data-testid="search-list"\n        >\n          <div className="absolute left-5 top-4"><SearchOwnerFilter /></div>\n          <EmptyAppCard',
            )
        );
      }
      if (id === searchRequests) {
        return source
          .replace(
            "export const useFetchSearchList = () => {",
            "export const useFetchSearchList = () => {\n  const [searchParams] = useSearchParams();\n  const searchOwner = searchParams.get('search_owner');",
          )
          .replace(
            "        debouncedSearchString,\n        filterValue,",
            "        debouncedSearchString,\n        searchOwner,\n        filterValue,",
          )
          .replace(
            "owner_ids: filterValue.owner,",
            "owner_ids: searchOwner ? [searchOwner] : filterValue.owner,",
          );
      }
      if (id === chats) {
        return (
          `import { ChatGroups, PersonalChatHeading } from ${JSON.stringify(chatGroups)};\n` +
          source
            .replace("import { CardContainer } from '@/components/card-container';\n", "")
            .replace(
              '<CardContainer className="flex-1 overflow-auto px-5">\n                {data?.chats.map((x) => (',
              "<ChatGroups chats={data.chats} renderChat={(x) => (",
            )
            .replace("                ))}\n              </CardContainer>", "                )} />")
            .replace("import { Spin } from '@/components/ui/spin';\n", "")
            .replace(
              "title={t('chat.chatApps')}\n              icon=\"chats\"",
              "leftPanel={<PersonalChatHeading />}",
            )
            .replace(
              /\{loading && !data\?\.chats\?\.length \? \([\s\S]*?\) : data/,
              "{loading && !data?.chats?.length ? null : data",
            )
        );
      }
      if (id === homeCard) {
        return source
          .replace(
            "  sharedBadge?: ReactNode;",
            "  sharedBadge?: ReactNode;\n  cardAvatar?: ReactNode;",
          )
          .replace("  sharedBadge,", "  sharedBadge,\n  cardAvatar,")
          .replace("<RAGFlowAvatar", "{cardAvatar ?? <RAGFlowAvatar")
          .replace("name={data.name}\n        />", "name={data.name}\n        />}");
      }
      if (id === resolve(original, "src/pages/agent/hooks/use-canvas-checklist.ts")) {
        return (
          `import { BuiltinCompilerOptions } from ${JSON.stringify(filter)};\n` +
          source.replace(
            "new Set(templateGroups.map((x) => x.id))",
            "new Set([...templateGroups.map((x) => x.id), ...BuiltinCompilerOptions.map((item) => item.value)])",
          )
        );
      }
      if (id === compilerGroups) {
        return (
          `import { BuiltinCompilerOptions } from ${JSON.stringify(filter)};\n` +
          source
            .replace(
              "groups.map((group) => ({ label: group.name, value: group.id }))",
              "groups.map((group) => ({ label: group.name, value: group.id })).concat(BuiltinCompilerOptions)",
            )
            .replace(
              "new Set(groups.map((group) => group.id))",
              "new Set([...groups.map((group) => group.id), ...BuiltinCompilerOptions.map((item) => item.value)])",
            )
        );
      }
      if (id === builtinSection) {
        const tabs = resolve(root, "src/settings/builtin-pipeline-tabs.tsx");
        return (
          `import { BuiltinPipelineTabs, usePipelineTab } from ${JSON.stringify(tabs)};\n` +
          source
            .replace(
              "  if (builtinItems.length === 0)",
              "  const tab = usePipelineTab(builtinItems);\n  if (builtinItems.length === 0)",
            )
            .replace(
              /<h2[^>]*>[\s\S]*?<\/h2>/,
              `<BuiltinPipelineTabs parserLabel={t('knowledgeConfiguration.builtInPipelines')} {...tab} />`,
            )
            .replace("{builtinItems.map(", "{tab.items.map(")
        );
      }
      if (id === builtinPipelineCard) {
        return (
          `import { CompilationAvatar, builtinPipelineAppearance } from ${JSON.stringify(compilationAppearance)};\n` +
          source
            .replace(
              "  const { t } = useTranslation();",
              "  const { t } = useTranslation();\n  const appearance = builtinPipelineAppearance(data.id);",
            )
            .replace("name: data.title ?? '',", "name: appearance?.title ?? data.title ?? '',")
            .replace(
              'testId="builtin-pipeline-card"',
              'testId="builtin-pipeline-card"\n      cardAvatar={appearance ? <CompilationAvatar appearance={appearance} /> : undefined}',
            )
        );
      }
      if (id === agentCard) {
        return (
          `import { CompilationAvatar, compilationAppearance } from ${JSON.stringify(compilationAppearance)};\n` +
          source
            .replace("  data: IFlow;", "  data: IFlow & { compilation_kind?: string };")
            .replace(
              "  const { navigateToAgent } = useNavigatePage();",
              '  const { navigateToAgent } = useNavigatePage();\n  const appearance = compilationAppearance(data.compilation_kind ?? "");',
            )
            .replace(
              'testId="agent-card"',
              'testId="agent-card"\n      cardAvatar={appearance ? <CompilationAvatar appearance={appearance} /> : undefined}',
            )
        );
      }
      if (id === compilationCard) {
        return (
          `import { CompilationAvatar, compilationAppearance } from ${JSON.stringify(compilationAppearance)};\n` +
          source
            .replace(
              "  data: ICompilationTemplateGroup;",
              "  data: ICompilationTemplateGroup & { auto_created?: boolean };",
            )
            .replace(
              "{kinds.map((kind) => (",
              '{data.auto_created && <Badge variant="secondary">自动创建</Badge>}\n            {kinds.map((kind) => (',
            )
            .replace(
              "  return (\n    <Card",
              `  const primaryAppearance = kinds.map(compilationAppearance).find(Boolean);

  return (
    <Card`,
            )
            .replace(
              "<RAGFlowAvatar",
              "{primaryAppearance ? <CompilationAvatar appearance={primaryAppearance} /> : <RAGFlowAvatar",
            )
            .replace(
              'className="w-8 h-8 shrink-0"\n        />',
              'className="w-8 h-8 shrink-0"\n        />}',
            )
        );
      }
      if (id === agentTabGroup) {
        const importTarget =
          "import { AgentTabCategory, AgentTabs, FlowTypeConfig } from './constant';";
        const mapTarget = "AgentTabs.map((flowType) => {";
        if (!source.includes(importTarget) || !source.includes(mapTarget)) {
          throw new Error("Could not update AgentTabGroup tabs");
        }
        return source
          .replace(
            importTarget,
            "import { AgentTabCategory, AgentTabs, FlowType, FlowTypeConfig } from './constant';",
          )
          .replace(
            mapTarget,
            "AgentTabs.filter((flowType) => flowType === FlowType.Agent).map((flowType) => {",
          );
      }
      if (id === agentTabHook) {
        const importTarget = "import { useSearchParams } from 'react-router';";
        const bodyTarget = `  const [searchUrl, setSearchUrl] = useSearchParams();

  const activeCategory = resolveTabCategory(
    searchUrl.get(AgentQuery.CanvasCategory),
  );`;
        if (!source.includes(importTarget) || !source.includes(bodyTarget)) {
          throw new Error("Could not update useAgentTab for /knowledge-compilation");
        }
        return (
          `import { compilerCategory, knowledgeCompilationPath, pipelineCategory } from ${JSON.stringify(routes)};\n` +
          source
            .replace(importTarget, "import { useLocation, useSearchParams } from 'react-router';")
            .replace(
              bodyTarget,
              `  const { pathname } = useLocation();
  const [searchUrl, setSearchUrl] = useSearchParams();
  const isKnowledgeCompilation = pathname.replace(/\\/+$/, '') === knowledgeCompilationPath;
  const rawCategory = searchUrl.get(AgentQuery.CanvasCategory);
  const activeCategory = isKnowledgeCompilation
    ? ((rawCategory === compilerCategory ? compilerCategory : pipelineCategory) as AgentTabCategory)
    : DefaultTabCategory;`,
            )
        );
      }
      if (id === navigateHooks) {
        const navTarget = `      navigate(
        canvasCategory
          ? \`\${Routes.Agents}?\${AgentQuery.CanvasCategory}=\${canvasCategory}\`
          : Routes.Agents,
      );`;
        if (!source.includes(navTarget)) {
          throw new Error("Could not update navigateToAgents for /knowledge-compilation");
        }
        return (
          `import { pipelinesHref } from ${JSON.stringify(routes)};\n` +
          source.replace(
            navTarget,
            `      navigate(
        canvasCategory === AgentCategory.DataflowCanvas
          ? pipelinesHref
          : Routes.Agents,
      );`,
          )
        );
      }
      if (id === agents) {
        return (
          `import { useLocation } from 'react-router';\n` +
          `import { CompilationFilter, compilationKind, isStandaloneCompiler } from ${JSON.stringify(filter)};\n` +
          `import { CompilationOwnerHeading, PipelineOwnerFilter, isStandalonePipeline, pipelineOwner } from ${JSON.stringify(pipelineFilter)};\n` +
          `import { BuiltinCompilationSection } from ${JSON.stringify(builtinCompilationSection)};\n` +
          source
            .replace(
              "  const viewer = useWorkspaceReadOnly();",
              "  const viewer = useWorkspaceReadOnly();\n  const { pathname } = useLocation();",
            )
            .replace(
              "const builtinVisible = shouldShowBuiltinForCategory(activeCategory);",
              "const builtinVisible = !pipelineOwner(pathname, searchUrl) && shouldShowBuiltinForCategory(activeCategory);",
            )
            .replace(
              "leftPanel={\n              <AgentTabGroup",
              "leftPanel={\n              isStandaloneCompiler(pathname, searchUrl) ? <CompilationFilter /> : isStandalonePipeline(pathname, searchUrl) ? <PipelineOwnerFilter /> : <AgentTabGroup",
            )
            .replace("loading: listLoading,", "loading: listLoading,\n    compilationListError,")
            .replace(
              "useGoToPreviousPageOnEmpty(data?.length, listLoading,",
              "useGoToPreviousPageOnEmpty(data?.length, listLoading || compilationListError,",
            )
            .replace(
              "  const emptyState = resolveAgentsEmptyState({",
              "  const isCompiler = activeType === FlowType.Compiler;\n  const emptyState = isCompiler ? 'content' : resolveAgentsEmptyState({",
            )
            .replace(
              '<CardContainer className="flex-1 overflow-auto px-5">',
              `<CardContainer className="flex-1 overflow-auto px-5">
              {isCompiler && (
                <div className="compilation-user-heading">
                  <CompilationOwnerHeading />
                  {!listLoading && (compilationListError
                    ? <p role="alert">编译算子加载失败，请刷新页面重试。</p>
                    : !data.length && <p>暂无可显示的编译算子</p>)}
                </div>
              )}`,
            )
            .replace(
              "              {builtinVisible && (\n                <BuiltinPipelineSection",
              `              {isCompiler && (
                <BuiltinCompilationSection kind={compilationKind(pathname, searchUrl)} searchString={debouncedSearchString} />
              )}
              {builtinVisible && (
                <BuiltinPipelineSection`,
            )
        );
      }
      if (id === editor) {
        return source
          .replace("import BackButton from '@/components/back-button';\n", "")
          .replace(
            "import { useFetchCompilationTemplateGroup } from '@/hooks/use-compilation-template-group-request';\n",
            "",
          )
          .replace(
            "import { isCreateCompilationTemplateGroup } from '@/utils/compilation-template-util';\n",
            "",
          )
          .replace(
            "import { resolveAgentsUrl } from './utils';",
            `import { compilationOperatorsHref } from ${JSON.stringify(routes)};`,
          )
          .replace("useNavigate, useParams, useSearchParams", "useNavigate, useParams")
          .replace(
            "  const [searchParams] = useSearchParams();\n  const agentsUrl = resolveAgentsUrl(searchParams.get('source'));",
            "  const agentsUrl = compilationOperatorsHref;",
          )
          .replace(
            "  const isCreate = isCreateCompilationTemplateGroup(id);\n  const { data: group } = useFetchCompilationTemplateGroup(id);\n\n",
            "",
          )
          .replace(/^      <header\b[\s\S]*?^      <\/header>\n\n/m, "");
      }
      if (id === userSettingRequest) {
        const target = `    queryKey: [UserSettingApiAction.UserInfo],
    initialData: {},
    gcTime: 0,`;
        if (!source.includes(target)) {
          throw new Error("Could not update useFetchUserInfo cache settings");
        }
        return source.replace(
          target,
          `    queryKey: [UserSettingApiAction.UserInfo],
    initialData: {},
    initialDataUpdatedAt: 0,
    staleTime: 60_000,
    gcTime: 5 * 60_000,`,
        );
      }
      if (id !== file) return;
      const start = source.indexOf("export const useFetchAgentListByPage =");
      const end = source.indexOf("\nexport ", start + 1);
      const hook = source.slice(start, end);
      if (
        start < 0 ||
        end < 0 ||
        !hook.includes("queryFn: async () => {") ||
        !hook.includes("canvasCategory,\n      filterValue,")
      ) {
        throw new Error("Could not attach the compilation kind filter to the agent list");
      }
      const updated = hook
        .replace(
          "  const { searchString",
          "  const { pathname } = useLocation();\n  const [searchParams] = useSearchParams();\n  const kind = compilationKind(pathname, searchParams);\n  const { searchString",
        )
        .replace(
          "const { pagination, setPagination } = useGetPaginationWithRouter();",
          `const { pagination: routePagination, setPagination } = useGetPaginationWithRouter();
  const isCompiler = canvasCategory === 'compilation_template_group';
  // Older browser preferences can contain values outside the Go list API's range.
  const savedPageSize = routePagination.pageSize;
  const validPageSize = Number.isInteger(savedPageSize) && savedPageSize >= 1 && savedPageSize <= 100;
  const pagination = isCompiler ? {
    ...routePagination,
    current: Number.isSafeInteger(routePagination.current) && routePagination.current > 0 ? routePagination.current : 1,
    pageSize: validPageSize ? savedPageSize : 50,
  } : routePagination;`,
        )
        .replace(
          "  const owner = filterValue.owner;",
          "  const ownPipelineId = pipelineOwner(pathname, searchParams);\n  const owner = ownPipelineId ? [ownPipelineId] : filterValue.owner;",
        )
        .replace("data, isFetching: loading", "data, isFetching: loading, isError")
        .replace(
          "      canvasCategory,\n      filterValue,",
          "      canvasCategory,\n      kind,\n      ownPipelineId,\n      filterValue,",
        )
        .replace(
          "queryFn: async () => {",
          `queryFn: async ({ signal }) => {
      if (kind) {
        return filterCompilationPage(kind, pagination.current, pagination.pageSize, async (page, pageSize) => {
          signal.throwIfAborted();
          const { data } = await agentService.listAgents({
            params: { ...requestParams, page, page_size: pageSize },
          }, true);
          if (data?.code !== 0 || !data.data) throw new Error(data?.message || '无法加载编译算子');
          return data.data;
        });
      }`,
        )
        .replace(
          "      return data?.data;",
          `      if (isCompiler && (data?.code !== 0 || !data.data)) {
        throw new Error(data?.message || '无法加载编译算子');
      }
      return data?.data;`,
        )
        .replace("    gcTime: 0,", "    staleTime: 15_000,\n    gcTime: 5 * 60_000,")
        .replace(
          "    loading,\n    searchString,",
          "    loading,\n    compilationListError: isCompiler && isError,\n    searchString,",
        );
      const routerImportTarget = "import { useParams, useSearchParams } from 'react-router';";
      const tagsTarget = `    queryKey: AgentKeys.tags(canvasCategory),
    initialData: [],
    gcTime: 0,`;
      const filtersTarget = `    queryKey: AgentKeys.filters(canvasCategory),
    initialData: { filter: { owner: [], canvas_category: [] }, total: 0 },
    gcTime: 0,`;
      const builtinTarget = `    queryKey: BuiltinPipelineKeys.list('builtin'),
    initialData: { canvas: [], total: 0 },
    gcTime: 0,`;
      if (!source.includes(routerImportTarget)) {
        throw new Error("Could not add useLocation to use-agent-request.ts");
      }
      if (!hook.includes("    gcTime: 0,")) {
        throw new Error("Could not update useFetchAgentListByPage cache settings");
      }
      if (!source.slice(end).includes(tagsTarget)) {
        throw new Error("Could not update useFetchAgentTags cache settings");
      }
      if (!source.slice(end).includes(filtersTarget)) {
        throw new Error("Could not update useFetchAgentFilters cache settings");
      }
      if (!source.slice(end).includes(builtinTarget)) {
        throw new Error("Could not update useFetchBuiltinPipelines cache settings");
      }
      const tail = source
        .slice(end)
        .replace(
          tagsTarget,
          `    queryKey: AgentKeys.tags(canvasCategory),
    initialData: [],
    initialDataUpdatedAt: 0,
    staleTime: 30_000,
    gcTime: 5 * 60_000,`,
        )
        .replace(
          filtersTarget,
          `    queryKey: AgentKeys.filters(canvasCategory),
    initialData: { filter: { owner: [], canvas_category: [] }, total: 0 },
    initialDataUpdatedAt: 0,
    staleTime: 30_000,
    gcTime: 5 * 60_000,`,
        )
        .replace(
          builtinTarget,
          `    queryKey: BuiltinPipelineKeys.list('builtin'),
    initialData: { canvas: [], total: 0 },
    initialDataUpdatedAt: 0,
    staleTime: 5 * 60_000,
    gcTime: 10 * 60_000,`,
        );
      return (
        `import { compilationKind, filterCompilationPage } from ${JSON.stringify(filter)};\n` +
        `import { pipelineOwner } from ${JSON.stringify(pipelineFilter)};\n` +
        source
          .slice(0, start)
          .replace(
            routerImportTarget,
            "import { useLocation, useParams, useSearchParams } from 'react-router';",
          ) +
        updated +
        tail
      );
    },
  };
}

function mysqlDataSourceSettings(): Plugin {
  const dataSourceConstant = resolve(
    original,
    "src/pages/user-setting/data-source/constant/index.tsx",
  );
  const logColumns = resolve(original, "src/pages/user-setting/data-source/log-columns.tsx");
  const helperPath = JSON.stringify(resolve(root, "src/settings/mysql-data-source-fields.ts"));
  const logSummaryPath = JSON.stringify(resolve(root, "src/settings/data-source-log-summary.tsx"));
  return {
    name: "mysql-data-source-settings",
    enforce: "pre",
    transform(source, id) {
      if (id === logColumns) {
        const importTarget = "import { getSummary } from './log-summary';";
        if (!source.includes(importTarget)) {
          throw new Error("Could not locate getSummary import in data-source/log-columns.tsx");
        }
        return source.replace(importTarget, `import { getSummary } from ${logSummaryPath};`);
      }
      if (id !== dataSourceConstant) return;
      const defaultsTarget = `  [DataSourceKey.MYSQL]: {
    name: '',
    source: DataSourceKey.MYSQL,
    config: {`;
      const fieldsTarget = `  const sourceFields = formFields[source] || [];`;
      if (!source.includes(defaultsTarget)) {
        throw new Error("Could not locate MySQL DataSourceFormDefaultValues block");
      }
      if (!source.includes(fieldsTarget)) {
        throw new Error("Could not locate sourceFields line in getDataSourceFieldsWithExtras");
      }
      return (
        `import { enhanceMySQLDataSourceFields, mysqlDataSourceExtraDefaults } from ${helperPath};\n` +
        source
          .replace(defaultsTarget, `${defaultsTarget}\n      ...mysqlDataSourceExtraDefaults,`)
          .replace(
            fieldsTarget,
            `  const rawSourceFields = formFields[source] || [];\n  const sourceFields = source === DataSourceKey.MYSQL ? enhanceMySQLDataSourceFields(rawSourceFields, { Select: FormFieldType.Select, Number: FormFieldType.Number, Tag: FormFieldType.Tag }) : rawSourceFields;`,
          )
      );
    },
  };
}

function sharedFormControls(): Plugin {
  const multiSelect = resolve(original, "src/components/ui/multi-select.tsx");
  const treeSelect = resolve(original, "src/components/ui/async-tree-select.tsx");

  return {
    name: "shared-form-controls",
    enforce: "pre",
    transform(source, id) {
      if (id === multiSelect) {
        return source.replace(
          "onClick={handleTogglePopover}",
          "data-form-select onClick={handleTogglePopover}",
        );
      }
      if (id === treeSelect) {
        return source.replace(
          '<div className="flex justify-between border px-2 py-1.5',
          '<div data-form-select className="flex justify-between border px-2 py-1.5',
        );
      }
    },
  };
}

export default defineConfig(({ mode }) => {
  const env = loadEnv(mode, process.cwd(), "");
  const apiTarget = env.DEV_API_TARGET || "http://127.0.0.1:9380";
  const adminTarget = env.DEV_ADMIN_TARGET || "http://127.0.0.1:9381";
  const tailwind = requireOriginal("tailwindcss");
  const { viteStaticCopy } = requireOriginal("vite-plugin-static-copy");
  const originalTailwind = requireOriginal("tailwindcss/loadConfig")(
    resolve(original, "tailwind.config.js"),
  );

  return {
    plugins: [
      platformMessages(),
      settingsRoutes(),
      workspaceLoading(),
      extractionWorkspace(root, original),
      datasetSettings(),
      pipelineModels(root, original),
      chatAssistantAvatar(),
      compilationWorkspace(),
      mysqlDataSourceSettings(),
      sharedFormControls(),
      react(),
      viteStaticCopy({
        targets: [
          { src: resolve(original, "public/iconfont.js"), dest: "." },
          { src: resolve(original, "public/logo.svg"), dest: "." },
          {
            src: resolve(original, "node_modules/monaco-editor/min/vs"),
            dest: ".",
          },
          {
            src: resolve(original, "public/pdfjs-dist/pdf.worker.min.js"),
            dest: "pdfjs-dist",
          },
          {
            src: resolve(original, "node_modules/pdfjs-dist/build/pdf.worker.js"),
            dest: "pdfjs-dist",
            rename: "chunk-pdf.worker.js",
            transform: chunkPdfWorker,
          },
          {
            src: resolve(original, "node_modules/pdfjs-dist/cmaps"),
            dest: "pdfjs-dist",
          },
          {
            src: resolve(original, "node_modules/pdfjs-dist/standard_fonts"),
            dest: "pdfjs-dist",
          },
        ],
      }),
    ],
    resolve: {
      alias: [
        {
          find: "./ragflow-logo",
          replacement: resolve(root, "src/settings/search-wordmark.tsx"),
        },
        {
          find: "./use-graph-highlight",
          replacement: resolve(root, "src/settings/use-artifact-graph-highlight.ts"),
        },
        {
          find: "@/utils/authorization-util",
          replacement: resolve(root, "src/settings/authorization.ts"),
        },
        {
          find: "@legacy-auth",
          replacement: resolve(original, "src/utils/authorization-util.ts"),
        },
        { find: "@", replacement: resolve(original, "src") },
        { find: "@legacy", replacement: original },
        { find: "@parent", replacement: resolve(original, "..") },
        ...[
          "pdfjs-dist",
          "react-hook-form",
          "@tanstack/react-query",
          "react-router",
          "dayjs",
          "@monaco-editor/react",
        ].map((name) => ({
          find: name,
          replacement: resolve(original, "node_modules", name),
        })),
      ],
      dedupe: ["react", "react-dom"],
    },
    css: {
      modules: { localsConvention: "camelCase" },
      postcss: {
        plugins: [
          tailwind({
            ...originalTailwind,
            content: originalTailwind.content.map((pattern: string) => resolve(original, pattern)),
          }),
          requireOriginal("autoprefixer")(),
        ],
      },
      preprocessorOptions: {
        less: {
          javascriptEnabled: true,
          additionalData: '@import "@/less/variable.less";\n@import "@/less/mixins.less";\n',
          modifyVars: { hack: 'true; @import "@/less/index.less";' },
        },
      },
    },
    build: {
      rollupOptions: {
        input: [resolve(root, "index.html"), resolve(root, "settings-content.html")],
      },
    },
    server: {
      fs: { allow: [root, original, resolve(root, "../docs/references")] },
      warmup: {
        clientFiles: [
          "./src/app.tsx",
          "./src/settings/content.tsx",
          "./src/settings/knowledge-compilation-tabs.tsx",
          "../web/src/pages/agents/index.tsx",
        ],
      },
      watch: {
        usePolling: env.DEV_USE_POLLING === "true",
        ignored: ["**/reference/paperclip/snapshot/**"],
      },
      proxy: {
        "/api/v1/admin": { target: adminTarget, changeOrigin: true, ws: true },
        "/api": { target: apiTarget, changeOrigin: true, ws: true },
        "/v1": { target: apiTarget, changeOrigin: true, ws: true },
      },
    },
  };
});
