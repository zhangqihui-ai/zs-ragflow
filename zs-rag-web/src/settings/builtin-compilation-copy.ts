import type { ICompilationTemplateBuiltin } from '../../../web/src/interfaces/database/compilation-template';
import type { ICompilationTemplateConfigRequest } from '../../../web/src/interfaces/request/compilation-template';

export function builtinCompilationPayload(template: ICompilationTemplateBuiltin, name: string) {
  const { description, kind, config } = template;
  return {
    name,
    description,
    templates: [{ name, description, kind, config: config as ICompilationTemplateConfigRequest }],
  };
}
