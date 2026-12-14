import { createContext, useContext } from 'react';

export const WorkspaceReadOnly = createContext(false);

export function useWorkspaceReadOnly() {
  return useContext(WorkspaceReadOnly);
}
