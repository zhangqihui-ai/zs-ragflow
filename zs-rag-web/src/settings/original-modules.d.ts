declare module '@/pages/user-setting/*' {
  const Component: import('react').ComponentType;
  export default Component;
}
declare module '@/components/theme-provider' {
  export const ThemeProvider: import('react').ComponentType<
    import('react').PropsWithChildren<{ storageKey: string }>
  >;
  export function useTheme(): {
    setTheme: (theme: 'light' | 'dark', persist?: boolean) => void;
  };
  export function useIsDarkTheme(): boolean;
}
declare module '@/components/ui/tooltip' {
  export const TooltipProvider: import('react').ComponentType<
    import('react').PropsWithChildren
  >;
}
declare module '@/components/ui/button' {
  export const Button: import('react').ComponentType<
    import('react').ButtonHTMLAttributes<HTMLButtonElement> & {
      variant?: 'outline';
    }
  >;
}
declare module '@/components/compilation-template-group' {
  export const CompilationTemplateGroupEditor: import('react').ComponentType<{
    onSuccess: () => void;
    onCancel: () => void;
    cancelText: string;
    builtinDefault: {
      template: import('../../../web/src/interfaces/database/compilation-template').ICompilationTemplateBuiltin;
      name: string;
      editable: boolean;
      pending: boolean;
      save: (values: {
        description?: string;
        config: import('../../../web/src/interfaces/request/compilation-template').ICompilationTemplateConfigRequest;
      }) => void;
      restore: () => void;
    };
  }>;
}
declare module '@/components/card-container' {
  export const CardContainer: import('react').ComponentType<
    import('react').PropsWithChildren
  >;
}
declare module '@/components/home-card' {
  export const HomeCard: import('react').ComponentType<{
    testId?: string;
    data: { name: string; description?: string };
    cardAvatar?: import('react').ReactNode;
    moreDropdown: import('react').ReactNode;
  }>;
}
declare module '@/hooks/use-agent-request' {
  export const AgentKeys: { list: () => readonly [string] };
}
declare module '@/hooks/use-compilation-template-group-request' {
  export const CompilationTemplateGroupKeys: { all: () => readonly [string] };
  export function useCreateCompilationTemplateGroup(): {
    loading: boolean;
    createGroup: (
      params: import('../../../web/src/interfaces/request/compilation-template').ICreateCompilationTemplateGroupRequestBody,
    ) => Promise<{
      code: number;
      message?: string;
      data?: import('../../../web/src/interfaces/database/compilation-template').ICompilationTemplateGroup;
    }>;
  };
}
declare module '@/components/originui/select-with-search' {
  type Option = { label: import('react').ReactNode; value: string };
  export type SelectWithSearchFlagProps = {
    options?: (
      | { label: import('react').ReactNode; options: Option[] }
      | Option
    )[];
    value?: string;
    placeholder?: string;
    disabled?: boolean;
    loading?: boolean;
    onChange?: (value: string) => void;
    renderMissingValue?: (value: string) => import('react').ReactNode;
    testId?: string;
  };
  export const SelectWithSearch: import('react').ComponentType<SelectWithSearchFlagProps>;
}
declare module '@/components/ui/sonner' {
  export const Toaster: import('react').ComponentType<{
    position: 'top-right';
    expand?: boolean;
    closeButton?: boolean;
  }>;
}
declare module '@/components/ui/toaster' {
  export const Toaster: import('react').ComponentType;
}
declare module '@/constants/common' {
  export const ThemeEnum: { Light: 'light'; Dark: 'dark' };
}
declare module '@/locales/config' {
  export function initLanguage(): Promise<void>;
}
declare module '@/ee/services/billingStatus' {
  export function fetchBillingStatus(): Promise<boolean>;
}
declare module '@legacy-auth' {
  export function getAuthorization(): string;
  export type CredentialStorage = {
    getAuthorization: () => string;
    getUserInfoObject: () => unknown;
    setAuthorization: (value: string) => void;
    saveLoginCredentials: (value: {
      authorization: string;
      token: string;
      userInfo: string;
    }) => void;
    removeAll: () => void;
  };
  const storage: CredentialStorage;
  export const adminStorage: CredentialStorage;
  export default storage;
}
declare module '@/pages/dataset/dataset' {
  const Component: import('react').ComponentType;
  export default Component;
}
declare module '@/pages/dataset/setting' {
  const Component: import('react').ComponentType;
  export default Component;
}
declare module '@/pages/chunk/parsed-result/add-knowledge/components/knowledge-chunk' {
  const Component: import('react').ComponentType<{
    artifactPanel: import('react').ComponentType<{
      onChangeKind: () => void;
      children: import('react').ReactNode;
    }>;
    onFocusChange: (focused: boolean) => void;
  }>;
  export default Component;
}
declare module '@/pages/chunk/*' {
  const Component: import('react').ComponentType;
  export default Component;
}
declare module '@/pages/document-viewer' {
  const Component: import('react').ComponentType;
  export default Component;
}
declare module '@/hooks/use-knowledge-request' {
  export function useFetchKnowledgeBaseConfiguration(): {
    data: { id: string; name: string; tenant_id?: string };
    loading: boolean;
  };
}
declare module '@/pages/agent/context' {
  export const OwnerTenantIdContext: import('react').Context<string>;
}
declare module '@/pages/dataset/contexts/knowledge-base-context' {
  export const KnowledgeBaseProvider: import('react').ComponentType<
    import('react').PropsWithChildren<{
      knowledgeBase: { id: string; name: string; tenant_id?: string };
      loading: boolean;
    }>
  >;
}
declare module '@/pages/dataset/*' {
  const Component: import('react').ComponentType;
  export default Component;
}
declare module '@/components/artifact-force-graph/types' {
  export interface ArtifactGraphLink {
    source: string | ArtifactGraphNode;
    target: string | ArtifactGraphNode;
  }
  export interface ArtifactGraphNode {
    x?: number;
    y?: number;
    __color: string;
    __radius: number;
    __neighbors?: ArtifactGraphNode[];
    __links?: ArtifactGraphLink[];
  }
}
declare module '@/components/artifact-force-graph/node-label' {
  export function renderNodeLabel(
    node: import('@/components/artifact-force-graph/types').ArtifactGraphNode,
    ctx: CanvasRenderingContext2D,
    scale: number,
  ): void;
}
declare module '@/components/artifact-force-graph/node-style' {
  export const DefaultLinkWidth: number;
  export const HighlightLinkWidth: number;
}
declare module '@/components/artifact-force-graph/utils' {
  export function getBaseLinkColor(element: HTMLElement | null): string;
  export function withAlpha(color: string, alpha: number): string;
}
declare module '@/pages/files' {
  const Component: import('react').ComponentType;
  export default Component;
}
declare module '@/pages/skills' {
  const Component: import('react').ComponentType;
  export default Component;
}
declare module '@/pages/memories' {
  const Component: import('react').ComponentType;
  export default Component;
}
declare module '@/pages/memory' {
  const Component: import('react').ComponentType;
  export default Component;
}
declare module '@/pages/memory/*' {
  const Component: import('react').ComponentType;
  export default Component;
}
declare module '@/pages/next-chats' {
  const Component: import('react').ComponentType;
  export default Component;
}
declare module '@/pages/next-chats/*' {
  const Component: import('react').ComponentType;
  export default Component;
}
declare module '@/pages/next-searches' {
  const Component: import('react').ComponentType;
  export default Component;
}
declare module '@/pages/next-search' {
  const Component: import('react').ComponentType;
  export default Component;
}
declare module '@/pages/next-search/share' {
  const Component: import('react').ComponentType;
  export default Component;
}
declare module '@/pages/next-search/ragflow-logo' {
  export const RAGFlowLogo: import('react').ComponentType<{
    showEmbedIcon?: boolean;
  }>;
}

declare module '@/pages/agents' {
  const Component: import('react').ComponentType;
  export default Component;
}

declare module '@/pages/agents/agent-templates' {
  const Component: import('react').ComponentType;
  export default Component;
}

declare module '@/pages/agents/agent-log-page' {
  const Component: import('react').ComponentType;
  export default Component;
}

declare module '@/pages/agent' {
  const Component: import('react').ComponentType;
  export default Component;
}

declare module '@/pages/agent/explore' {
  const Component: import('react').ComponentType;
  export default Component;
}

declare module '@/pages/agent/share' {
  const Component: import('react').ComponentType;
  export default Component;
}

declare module '@/pages/builtin-pipeline' {
  const Component: import('react').ComponentType;
  export default Component;
}

declare module '@/pages/dataflow-result' {
  const Component: import('react').ComponentType;
  export default Component;
}

declare module '@/hooks/use-user-setting-request' {
  export function useFetchUserInfo(): {
    data: { id?: string; nickname?: string; email?: string };
  };
  export function useFetchTenantInfo(): { data: { tenant_id?: string } };
}

declare module '@/hooks/use-dataset-nav-request' {
  export function useFetchDatasetNav(): {
    data?: { total: number } | null;
    loading: boolean;
  };
}

declare module '@/hooks/use-knowledge-request' {
  export function useFetchArtifactTopicList(): {
    topics: unknown[];
    loading: boolean;
  };
  export function useFetchDatasetStructureGraph(kind: string): {
    data?: {
      total_entities?: number;
      total_relations?: number;
      templates?: { entities?: unknown[]; relations?: unknown[] }[];
    } | null;
    loading: boolean;
  };
}

declare module '@/components/ragflow-avatar' {
  export const RAGFlowAvatar: import('react').ComponentType<
    import('react').HTMLAttributes<HTMLSpanElement> & {
      name?: string;
      avatar?: string;
    }
  >;
}

declare module '@/components/next-markdown-content' {
  const MarkdownContent: import('react').ComponentType<{
    content: string;
    loading: boolean;
  }>;
  export default MarkdownContent;
}

declare module '@/hooks/route-hook' {
  export function useGetKnowledgeSearchParams(): {
    knowledgeId: string;
    documentId: string;
  };
}

declare module '@/hooks/use-document-request' {
  export function useFetchDocumentStructureGraphById(
    datasetId: string,
    documentId: string,
  ): {
    data: { templates: unknown[] } | null | undefined;
    loading: boolean;
    isPlaceholderData: boolean;
  };
}

declare module '@/components/create-button' {
  import type { ButtonHTMLAttributes, ComponentType } from 'react';
  export const CreateButton: ComponentType<
    ButtonHTMLAttributes<HTMLButtonElement>
  >;
}

declare module '@/components/ui/input' {
  export const Input: import('react').ComponentType<
    import('react').InputHTMLAttributes<HTMLInputElement>
  >;
}

declare module '@/hooks/use-llm-request' {
  export function useFetchDefaultModels(): {
    data: { model_id?: string; model_type: string; model_name: string; enable: boolean }[];
    loading: boolean;
  };
}

declare module '@/components/model-tree-select' {
  export const ModelTreeSelect: import('react').ComponentType<{
    modelTypes: string[];
    value: string;
    disabled?: boolean;
    className?: string;
    testId?: string;
    onChange: (value: string) => void;
  }>;
}

declare module '@/components/model-tree-select' {
  export function useModelTree(options: {modelTypes:string[];ownerTenantId?:string;providers?:string[]}): {
    models: import('../datasets-api').Model[];
    isFetched:boolean;
    isError:boolean;
  };
}
declare module '@/constants/llm' {
  export const ModelTypeProviderMap: Record<string,string[]>;
}
declare module '@/components/llm-select/llm-label' {
  export const MissingModelLabel: import('react').ComponentType<{value:string;ownerTenantId?:string}>;
}
declare module '@/hooks/use-agent-request' {
  export function useFetchBuiltinPipelines(): {data:{canvas:import('../datasets-api').BuiltinParser[]};loading:boolean};
}
declare module '@/hooks/use-pipeline-version-request' {
  export function useFetchPipelineVersionCatalog(): { data?:import('../datasets-api').Pipeline[];loading:boolean };
}
declare module '@/hooks/use-parser-options' {
  export function parseParserOptionValue(value:string): {kind:string;rawId:string;versionId?:string}|null;
}
