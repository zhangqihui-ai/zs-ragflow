import { useWorkspaceReadOnly } from '@/hooks/use-workspace-read-only';

export function useDatasetEditButtonDisabled() {
  return useWorkspaceReadOnly();
}

export function useDatasetManageButtonDisabled() {
  return useWorkspaceReadOnly();
}
