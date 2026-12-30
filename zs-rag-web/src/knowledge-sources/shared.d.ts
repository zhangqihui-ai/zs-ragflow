type SourceTemplate = {
  id: string;
  icon: import("react").ReactNode;
  name: string;
  description: string;
};
type SourceEntry = {
  id: string;
  name: string;
  source: string;
  status: string;
  refresh_freq: number;
  target_folder_id: string;
  kb_ids?: string[];
  kb_names?: Record<string, string>;
  linked_kbs?: { kb_id: string; kb_name: string }[];
  can_manage?: boolean;
  folder_name?: string;
  managed_count?: number;
  next_sync_at?: number;
};
type ConnectorGroup = SourceTemplate & { list: SourceEntry[] };
declare module "@/pages/user-setting/data-source/hooks" {
  export function useListDataSource(
    tenantId?: string,
    enabled?: boolean,
  ): {
    list?: SourceEntry[];
    categorizedList: ConnectorGroup[];
    isFetching: boolean;
  };
  export function useAddDataSource(options: Record<string, never>): {
    addSource?: SourceTemplate;
    addLoading: boolean;
    addingModalVisible: boolean;
    showAddingModal: (template: SourceTemplate) => void;
    hideAddingModal: () => void;
    handleAddOk: (data: unknown) => Promise<boolean>;
  };
}
declare module "@/pages/user-setting/data-source/constant" {
  export function useDataSourceInfo(): {
    dataSourceInfo: Record<string, Omit<SourceTemplate, "id">>;
  };
}
declare module "@/pages/user-setting/data-source/component/added-source-card" {
  export const AddedSourceCard: import("react").ComponentType<ConnectorGroup>;
}
declare module "@/pages/user-setting/data-source/add-datasource-modal" {
  const Modal: import("react").ComponentType<{
    sourceData: SourceTemplate;
    visible: boolean;
    loading: boolean;
    hideModal: () => void;
    onOk: (data: unknown) => Promise<boolean>;
  }>;
  export default Modal;
}
declare module "@/components/icon-font" {
  export function FileIcon(props: {
    name: string;
    className?: string;
    type?: string;
  }): import("react").ReactElement;
}
declare module "@/utils/document-util" {
  export function getExtension(name: string): string;
  export function isSupportedPreviewDocumentType(extension: string): boolean;
}
type SourceValues = { name: string; source: string; config: Record<string, unknown> };
type SourceField = {
  name: string;
  hidden?: boolean;
  type: string;
  label?: string;
  placeholder?: string;
  required?: boolean;
  defaultValue?: unknown;
  options?: { label: string; value: string }[];
  shouldRender?: (values: SourceValues) => boolean;
};
type SourceFormRef = {
  getFilteredValues: () => SourceValues;
  trigger: (fields: string[]) => Promise<boolean>;
  watchDirty: (watch: (dirty: boolean, values: SourceValues) => void) => () => void;
};
declare module "@/locales/config" {
  const i18n: { t: (key: string, options?: object) => string };
  export default i18n;
}
declare module "@/components/dynamic-form" {
  export const DynamicForm: {
    Root: import("react").ComponentType<{
      fields: SourceField[];
      ref: import("react").Ref<SourceFormRef>;
      onSubmit: () => void;
      defaultValues: SourceValues;
      resetOptions: { keepValues: boolean };
    }>;
  };
}
declare module "@/pages/user-setting/data-source/constant" {
  export const DataSourceFormDefaultValues: Record<string, SourceValues>;
  export function getDataSourceFormBaseFields(t: unknown): SourceField[];
  export function getDataSourceFieldsWithExtras(t: unknown, source: string): SourceField[];
  export function mergeDataSourceFormValues(
    initial: SourceValues,
    stored: Partial<SourceValues>,
  ): SourceValues;
}
