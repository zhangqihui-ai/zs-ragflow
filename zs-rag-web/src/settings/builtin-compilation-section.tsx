import { CardContainer } from '@/components/card-container';
import { HomeCard } from '@/components/home-card';
import { AgentKeys } from '@/hooks/use-agent-request';
import { useCreateCompilationTemplateGroup } from '@/hooks/use-compilation-template-group-request';
import { useQueryClient } from '@tanstack/react-query';
import { Copy } from 'lucide-react';
import { useRef, useState } from 'react';
import { Link } from 'react-router';
import type { ICompilationTemplateBuiltin } from '../../../web/src/interfaces/database/compilation-template';
import { builtinCompilationEditorPath } from '../library-routes';
import { useBuiltinCompilationDefaults } from './builtin-compilation-defaults';
import { builtinCompilationPayload } from './builtin-compilation-copy';
import { CompilationAvatar, compilationAppearance } from './compilation-appearance';
import { CompilationKinds } from './compilation-filter';

const Descriptions = {
  knowledge_graph: '提取实体与关系，构建知识图谱。',
  mind_map: '归纳主题与分支，生成思维导图。',
  page_index: '识别文档各级标题并建立位置索引。',
  timeline: '提取事件，按时间顺序组织。',
  tree: '分层聚合文档切片，生成目录树。',
  wiki: '围绕实体归纳知识，生成百科条目。',
};

export function BuiltinCompilationSection({ kind, searchString }: {
  kind: string | null;
  searchString: string;
}) {
  const { data, isPending, error: catalogError } = useBuiltinCompilationDefaults();
  const { createGroup, loading: copying } = useCreateCompilationTemplateGroup();
  const queryClient = useQueryClient();
  const copyInProgress = useRef(false);
  const [error, setError] = useState('');
  const keywords = searchString.trim().toLowerCase();

  async function copyTemplate(template: ICompilationTemplateBuiltin, name: string) {
    if (copyInProgress.current) return;
    copyInProgress.current = true;
    setError('');
    try {
      const result = await createGroup(builtinCompilationPayload(template, name));
      if (result.code !== 0) {
        setError(result.message || '复制模板失败，请重试。');
        return;
      }
      await queryClient.invalidateQueries({ queryKey: AgentKeys.list() });
    } catch (reason) {
      setError(reason instanceof Error ? reason.message : '复制模板失败，请重试。');
    } finally {
      copyInProgress.current = false;
    }
  }

  const cards = CompilationKinds.flatMap(([templateKind, name]) => {
    if (kind && templateKind !== kind) return [];
    const template = data?.templates.find((item) => item.kind === templateKind);
    const appearance = compilationAppearance(templateKind);
    const description = Descriptions[templateKind];
    if (!template || !appearance || ![name, description, template.display_name, templateKind]
      .some((text) => text.toLowerCase().includes(keywords))) return [];
    return [{ template, name, appearance, description }];
  });

  return (
    <section className="compilation-builtin-section" aria-labelledby="compilation-builtin-heading">
      <h2 id="compilation-builtin-heading">内置编译算子模板</h2>
      {(error || catalogError) && <p role="alert">{error || catalogError?.message}</p>}
      {cards.length > 0 ? (
        <CardContainer>
          {cards.map(({ template, name, appearance, description }) => (
            <HomeCard
              key={template.id}
              testId="builtin-compilation-card"
              data={{ name, description }}
              cardAvatar={<CompilationAvatar appearance={appearance} />}
              moreDropdown={
                <>
                  <Link
                    className="compilation-default-link"
                    to={builtinCompilationEditorPath + '/' + encodeURIComponent(template.id)}
                    aria-label={`配置 ${name}`}
                  />
                  <button
                    type="button"
                    className="compilation-copy-button"
                    title="复制模板"
                    aria-label={`复制 ${name} 模板`}
                    disabled={copying}
                    onClick={() => void copyTemplate(template, name)}
                  >
                    <Copy size={16} aria-hidden="true" />
                  </button>
                </>
              }
            />
          ))}
        </CardContainer>
      ) : !isPending && !catalogError && <p>暂无可显示的内置模板</p>}
    </section>
  );
}
