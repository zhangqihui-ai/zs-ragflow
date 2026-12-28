type SourceTemplate = {
  id: string;
  icon: import("react").ReactNode;
  name: string;
  description: string;
};
type SourceEntry = { id: string; name: string; source: string };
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
declare module "@/utils/document-util" {
  export function getExtension(name: string): string;
  export function isSupportedPreviewDocumentType(extension: string): boolean;
}
