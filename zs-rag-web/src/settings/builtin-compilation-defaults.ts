import { useQuery } from '@tanstack/react-query';
import type { ICompilationTemplateBuiltin } from '../../../web/src/interfaces/database/compilation-template';
import { api, readSession } from '../session';

const BuiltinDefaultsEndpoint = '/api/v1/compilation-templates/builtin-defaults';
export const BuiltinDefaultsKey = ['builtin-compilation-defaults'] as const;

export function useBuiltinCompilationDefaults() {
  return useQuery({
    queryKey: BuiltinDefaultsKey,
    queryFn: ({ signal }) => api<{ templates: ICompilationTemplateBuiltin[]; editable: boolean }>(
      BuiltinDefaultsEndpoint, { signal }, readSession(),
    ),
  });
}

export function updateBuiltinCompilationDefault(id: string, options: RequestInit) {
  return api(BuiltinDefaultsEndpoint + '/' + encodeURIComponent(id), options, readSession());
}
