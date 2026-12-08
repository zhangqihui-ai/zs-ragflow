import { Collapse } from '@/components/collapse';
import CopyToClipboard from '@/components/copy-to-clipboard';
import { Button } from '@/components/ui/button';
import { usePublishedMcpEndpoints } from '@/hooks/use-mcp-request';
import type { PublishedMcpEndpoint } from '@/interfaces/database/mcp-server';
import { useTranslation } from 'react-i18next';

function PublishedMcpCard({ endpoint }: { endpoint: PublishedMcpEndpoint }) {
  const { t } = useTranslation();
  const { name, path, tools } = endpoint;
  const config = JSON.stringify(
    {
      mcpServers: {
        [name]: {
          type: 'streamable-http',
          url: new URL(path, window.location.origin).href,
          headers: { Authorization: 'Bearer <RAGFLOW_API_KEY>' },
        },
      },
    },
    null,
    2,
  );
  const label =
    endpoint.label ||
    t(`mcp.publishedEndpoint.${name}`, { defaultValue: name });

  return (
    <article className="min-w-0 rounded-lg border border-border-default bg-bg-card p-4">
      <Collapse
        title={
          <span className="block min-w-0 text-left">
            <span className="block break-words text-sm font-medium text-text-primary">
              {label}
            </span>
            <code className="block break-all text-xs text-text-secondary">
              {path}
            </code>
          </span>
        }
      >
        <div className="flex flex-wrap items-center justify-between gap-2">
          <h4 className="text-sm font-medium">{t('mcp.connectionConfig')}</h4>
          <CopyToClipboard
            text={config}
            aria-label={`${label} · ${t('mcp.copyConnectionConfig')}`}
            variant="outline"
            size="icon-sm"
          />
        </div>
        <pre className="mt-2 overflow-x-auto rounded-md border border-border-default bg-bg-base p-3 text-xs">
          <code>{config}</code>
        </pre>
        <h4 className="mt-4 text-sm font-medium">{t('mcp.publishedTools')}</h4>
        <ul className="mt-1 divide-y divide-border-default">
          {tools.map((tool) => (
            <li key={tool.name} className="space-y-1 py-2">
              <code className="break-all text-sm">{tool.name}</code>
              {tool.description && (
                <p className="break-words text-xs leading-relaxed text-text-secondary">
                  {tool.description}
                </p>
              )}
            </li>
          ))}
        </ul>
      </Collapse>
    </article>
  );
}

export function PublishedMcpSection() {
  const { t } = useTranslation();
  const {
    data: endpoints,
    isPending,
    isError,
    isFetching,
    refetch,
  } = usePublishedMcpEndpoints();

  function refreshEndpoints() {
    void refetch();
  }

  return (
    <section className="mt-8 space-y-4 border-t border-border-default pt-5">
      <div className="space-y-1">
        <h2 className="text-base font-medium text-text-primary">
          {t('mcp.publishedServer')}
        </h2>
        <p className="text-sm text-text-secondary">
          {t('mcp.connectionConfigHelp')}
        </p>
      </div>
      {isPending ? (
        <p role="status" className="text-sm text-text-secondary">
          {t('mcp.loadingPublishedEndpoints')}
        </p>
      ) : isError ? (
        <div className="flex flex-wrap items-center gap-2">
          <p role="alert" className="text-sm text-text-secondary">
            {t('mcp.publishedEndpointsUnavailable')}
          </p>
          <Button
            variant="outline"
            size="sm"
            onClick={refreshEndpoints}
            disabled={isFetching}
          >
            {t('dashboard.retry')}
          </Button>
        </div>
      ) : (
        <div className="grid items-start gap-4 xl:grid-cols-2">
          {endpoints?.map((endpoint) => (
            <PublishedMcpCard key={endpoint.name} endpoint={endpoint} />
          ))}
        </div>
      )}
    </section>
  );
}
