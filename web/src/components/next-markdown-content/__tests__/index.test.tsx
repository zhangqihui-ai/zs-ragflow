import {
  fireEvent,
  render,
  screen,
  waitFor,
  within,
} from '@testing-library/react';

import MarkdownContent from '..';
import { useFetchArtifactPage } from '@/hooks/use-knowledge-request';
import { getArtifactsStructure } from '@/services/knowledge-service';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';

// Load the real preview synchronously because Jest's CommonJS transform leaves dynamic imports intact.
jest.mock('react', () => ({
  ...jest.requireActual('react'),
  lazy: (load: () => Promise<unknown>) =>
    load.toString().includes('graph-citation-preview')
      ? jest.requireActual('@/components/graph-citation-preview').default
      : jest.requireActual('@/components/wiki-citation-preview').default,
}));

jest.mock('@/services/knowledge-service', () => ({
  getArtifactsStructure: jest.fn(),
}));

jest.mock('@/components/artifact-force-graph', () => ({
  __esModule: true,
  default: ({
    highlightNodeId,
    selectedConnectionId,
  }: {
    highlightNodeId: string;
    selectedConnectionId: string;
  }) => (
    <div
      data-testid="citation-graph"
      data-focus={highlightNodeId}
      data-connection={selectedConnectionId}
    />
  ),
}));

jest.mock('@/pages/dataset/compilation/graph-relation-sources', () => ({
  GraphRelationSources: () => <p>关系原文</p>,
}));

jest.mock('react-i18next', () => ({
  useTranslation: () => ({ t: (key: string) => key }),
}));

jest.mock('@/hooks/use-document-request', () => ({
  useFetchDocumentThumbnailsByIds: () => ({
    setDocumentIds: jest.fn(),
    data: {},
  }),
}));

jest.mock('@/hooks/use-loading-pause', () => ({
  useLoadingPause: () => false,
}));

jest.mock('@/hooks/use-knowledge-request', () => ({
  useFetchArtifactPage: jest.fn(),
}));

jest.mock('@/components/markdown-editor', () => ({
  __esModule: true,
  default: ({
    content,
    onWikiLinkClick,
  }: {
    content: string;
    onWikiLinkClick: (pageType: string, slug: string) => void;
  }) => {
    const ReactLib = jest.requireActual('react');
    return ReactLib.createElement(
      'div',
      null,
      content,
      ReactLib.createElement(
        'button',
        {
          onClick: () => onWikiLinkClick('entity', 'system/知识库'),
        },
        '知识库',
      ),
    );
  },
}));

// Only the artifact download handlers use these; mocking them keeps the
// file-util → service → i18n-config import chain out of the suite.
jest.mock('@/utils/file-util', () => ({
  downloadFileFromBlob: jest.fn(),
}));

jest.mock('@/utils/request', () => ({
  __esModule: true,
  default: jest.fn(),
}));

// Render the highlighter as a plain <pre>: the assertions target citation
// resolution, not code highlighting.
jest.mock('react-syntax-highlighter', () => ({
  __esModule: true,
  default: ({ children }: any) => {
    const ReactLib = jest.requireActual('react');
    return ReactLib.createElement('pre', null, children);
  },
}));

// react-markdown and the remark/rehype packages are ESM-only and jest does
// not transform node_modules, so the real parser cannot run here. The
// production pipeline wraps every text node in <custom-typography>; this
// mock feeds the full content string through that same component, which is
// where citation markers are replaced.
jest.mock('react-markdown', () => ({
  __esModule: true,
  default: ({ children, components }: any) => {
    const ReactLib = jest.requireActual('react');
    const linkMatch = String(children).match(/^\[([^\]]+)\]\(([^)]+)\)$/);
    if (linkMatch) {
      const Anchor = components.a;
      return ReactLib.createElement(
        Anchor,
        { href: linkMatch[2] },
        linkMatch[1],
      );
    }
    const CustomTypography = components['custom-typography'];
    return ReactLib.createElement(CustomTypography, null, String(children));
  },
}));

jest.mock('rehype-katex', () => jest.fn());
jest.mock('rehype-raw', () => jest.fn());
jest.mock('unist-util-visit-parents', () => ({ visitParents: jest.fn() }));
jest.mock('@/constants/markdown-remark-plugins', () => ({
  MarkdownRemarkPlugins: [],
  MarkdownRemarkPluginsLite: [],
}));
jest.mock('@/constants/markdown-rehype-plugins', () => ({
  RehypeSanitizeAssistantMarkdown: jest.fn(),
}));

// Radix HoverCard only mounts its content on hover; render eagerly so the
// resolved chunk content is assertable in the DOM.
jest.mock('@/components/ui/hover-card', () => ({
  HoverCard: ({ children }: any) => {
    const ReactLib = jest.requireActual('react');
    return ReactLib.createElement(
      'div',
      { 'data-testid': 'citation' },
      children,
    );
  },
  HoverCardTrigger: ({ children }: any) => {
    const ReactLib = jest.requireActual('react');
    return ReactLib.createElement('span', { 'data-testid': 'chip' }, children);
  },
  HoverCardContent: ({ children }: any) => {
    const ReactLib = jest.requireActual('react');
    return ReactLib.createElement(
      'div',
      { 'data-testid': 'popover' },
      children,
    );
  },
}));

// The citation popover is portaled to escape clipping containers. The real
// Radix Portal requires the HoverCard Root context, which the mock above
// removes; pass children through instead.
jest.mock('@radix-ui/react-hover-card', () => ({
  Portal: ({ children }: any) => children,
}));

jest.mock('@/components/svg-icon', () => ({
  __esModule: true,
  default: () => {
    const ReactLib = jest.requireActual('react');
    return ReactLib.createElement('span');
  },
}));

jest.mock('@/components/image', () => ({
  __esModule: true,
  default: () => null,
  AuthenticatedImg: () => null,
}));

const buildChunk = (id: string, content: string, documentId: string) => ({
  id,
  chunk_id: id,
  content,
  content_with_weight: content,
  document_id: documentId,
  doc_id: documentId,
  image_id: '',
  img_id: '',
});

const HappyPrince = buildChunk(
  'a2d067519c9e0db1',
  'HAPPY_PRINCE_CHUNK_CONTENT',
  'doc-happy-prince',
);
const Nightingale = buildChunk(
  'b3e178620da1fc42',
  'NIGHTINGALE_CHUNK_CONTENT',
  'doc-nightingale',
);

// reference.chunks ships in retrieval order — Happy Prince ranked first —
// while the answer cites Nightingale first. The array shape is what the Go
// agent run actually sends on the wire.
const buildReference = () =>
  ({
    chunks: [HappyPrince, Nightingale],
    doc_aggs: {
      'doc-happy-prince': {
        doc_id: 'doc-happy-prince',
        doc_name: 'The Happy Prince.txt',
        count: 1,
      },
      'doc-nightingale': {
        doc_id: 'doc-nightingale',
        doc_name: 'The Nightingale and the Rose.txt',
        count: 1,
      },
    },
    total: 2,
  }) as any;

const chipTexts = () =>
  screen.getAllByTestId('chip').map((chip) => chip.textContent);
const popoverTexts = () =>
  screen.getAllByTestId('popover').map((popover) => popover.textContent);

describe('MarkdownContent citations', () => {
  it('opens the cited edge in a focused graph drawer without navigating', async () => {
    const relation = {
      dataset_id: 'kb',
      template_id: 'template',
      focus: '武松',
      from: '陈文昭',
      to: '武松',
      type: 'related',
    };
    jest.mocked(getArtifactsStructure).mockResolvedValue({
      data: {
        data: {
          templates: [
            {
              template_id: 'template',
              kind: 'knowledge_graph',
              entities: [
                { id: 'wu', name: '武松' },
                { id: 'chen', name: '陈文昭' },
              ],
              relations: [
                { from: 'wu', to: 'chen', type: 'other' },
                { from: 'chen', to: 'wu', type: 'related' },
              ],
            },
          ],
        },
      },
    } as never);
    const reference = buildReference();
    reference.chunks[0] = { ...HappyPrince, graph_relations: [relation] };
    const location = window.location.href;
    const client = new QueryClient();
    render(
      <QueryClientProvider client={client}>
        <MarkdownContent
          content="Answer [ID:0]"
          loading={false}
          reference={reference}
        />
      </QueryClientProvider>,
    );
    const popover = within(screen.getByTestId('popover'));
    expect(popover.getByText('HAPPY_PRINCE_CHUNK_CONTENT')).toBeInTheDocument();
    fireEvent.click(popover.getByRole('button', { name: /陈文昭 → 武松/ }));
    const drawer = await screen.findByRole('dialog', {
      name: 'chat.citationGraph',
    });
    const graph = await within(drawer).findByTestId('citation-graph');
    expect(graph).toHaveAttribute('data-focus', 'wu');
    expect(graph).toHaveAttribute('data-connection', '["chen","wu"]');
    const selected = within(drawer).getByRole('button', {
      name: /陈文昭 → 武松/,
    });
    expect(selected).toHaveAttribute('aria-expanded', 'true');
    expect(getArtifactsStructure).toHaveBeenCalledWith(
      'kb',
      'graph',
      '武松',
      'template',
    );
    fireEvent.click(within(drawer).getByRole('button', { name: 'Close' }));
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument();
    expect(window.location.href).toBe(location);
  });

  it('opens the cited document-scoped Wiki entry in a drawer without navigating', async () => {
    const fetchArtifact = jest.mocked(useFetchArtifactPage);
    fetchArtifact.mockImplementation((artifact) => ({
      data: {
        title: artifact?.slug === 'system/知识库' ? '知识库' : 'API 网关',
        content_md_rendered: 'Wiki 条目正文',
        page_type: 'entity',
        slug: 'system/网关',
        summary: '',
        entity_names: [],
        outlinks: [],
        related_kb_pages: [],
        source_chunk_ids: [],
        source_doc_ids: ['source-doc'],
      },
      loading: false,
    }));
    const location = window.location.href;
    const reference = buildReference();
    reference.chunks[0] = {
      ...HappyPrince,
      wiki_pages: [
        {
          dataset_id: 'kb',
          page_id: 'wiki-entry',
          page_type: 'entity',
          slug: 'system/网关',
          title: 'API 网关',
          document_id: 'source-doc',
        },
      ],
    };
    render(
      <MarkdownContent
        content="Answer [ID:0]"
        loading={false}
        reference={reference}
      />,
    );
    expect(chipTexts()).toEqual(['[1]']);
    const popover = within(screen.getByTestId('popover'));
    expect(popover.getByText('HAPPY_PRINCE_CHUNK_CONTENT')).toBeInTheDocument();
    expect(
      popover.getByRole('button', { name: 'The Happy Prince.txt' }),
    ).toBeInTheDocument();
    expect(fetchArtifact).not.toHaveBeenCalled();
    fireEvent.click(popover.getByRole('button', { name: 'API 网关' }));
    const drawer = await screen.findByRole('dialog', { name: 'API 网关' });
    expect(within(drawer).getByText('Wiki 条目正文')).toBeInTheDocument();
    expect(fetchArtifact).toHaveBeenCalledWith(
      expect.objectContaining({ page_type: 'entity', slug: 'system/网关' }),
      true,
      { datasetId: 'kb', pageId: 'wiki-entry', documentId: 'source-doc' },
    );
    fireEvent.click(within(drawer).getByRole('button', { name: '知识库' }));
    expect(screen.getByRole('dialog', { name: '知识库' })).toBe(drawer);
    expect(fetchArtifact).toHaveBeenLastCalledWith(
      expect.objectContaining({ page_type: 'entity', slug: 'system/知识库' }),
      true,
      { datasetId: 'kb', pageId: undefined, documentId: 'source-doc' },
    );
    fireEvent.click(
      within(drawer).getByRole('button', { name: 'common.back' }),
    );
    expect(screen.getByRole('dialog', { name: 'API 网关' })).toBe(drawer);
    fireEvent.click(within(drawer).getByRole('button', { name: 'Close' }));
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument();
    expect(window.location.href).toBe(location);
  });

  it('isolates reasoning link definitions from answer citations', () => {
    render(
      <MarkdownContent
        content={
          '<think>Sources:\n\n[ID:0]: 摘录\n[ID:1]: 另一条摘录\n\n</think>\n\nAnswer [ID:1]; detail [ID:0]; again [ID:1].'
        }
        loading={false}
        reference={buildReference()}
      />,
    );

    const reasoning = screen.getByText('chat.thought').closest('details')!;
    expect(within(reasoning).getByText(/另一条摘录/)).toBeInTheDocument();
    expect(within(reasoning).queryByTestId('chip')).toBeNull();
    expect(chipTexts()).toEqual(['[1]', '[2]', '[1]']);
    const popovers = popoverTexts();
    expect(popovers[0]).toContain('NIGHTINGALE_CHUNK_CONTENT');
    expect(popovers[1]).toContain('HAPPY_PRINCE_CHUNK_CONTENT');
    expect(popovers[2]).toContain('NIGHTINGALE_CHUNK_CONTENT');
  });

  it('links a workflow document ID to a retrieved passage from that document', () => {
    const documentId = '890405543ef84e2dbe4bf88061f804a1';
    const unmatchedId = 'aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa';
    const reference = buildReference();
    reference.chunks[1] = buildChunk(
      Nightingale.id,
      Nightingale.content,
      documentId,
    );
    render(
      <MarkdownContent
        content={`来源（文档ID: ${documentId}）。文档ID：${unmatchedId}`}
        loading={false}
        reference={reference}
      />,
    );
    expect(chipTexts()).toEqual(['[1]']);
    expect(popoverTexts()[0]).toContain('NIGHTINGALE_CHUNK_CONTENT');
    expect(screen.queryByText(documentId, { exact: false })).toBeNull();
    expect(screen.getByText(unmatchedId, { exact: false })).toBeInTheDocument();
  });

  it('resolves agent [ID:<chunkId>] markers by chunk id, not citation order', () => {
    render(
      <MarkdownContent
        content={
          'The same volume includes The Nightingale and the Rose [ID:b3e178620da1fc42] and the tears of the prince [ID:a2d067519c9e0db1].'
        }
        loading={false}
        reference={buildReference()}
      />,
    );

    expect(chipTexts()).toEqual(['[1]', '[2]']);
    const popovers = popoverTexts();
    expect(popovers[0]).toContain('NIGHTINGALE_CHUNK_CONTENT');
    expect(popovers[0]).toContain('The Nightingale and the Rose.txt');
    expect(popovers[1]).toContain('HAPPY_PRINCE_CHUNK_CONTENT');
    expect(popovers[1]).toContain('The Happy Prince.txt');
  });

  it('resolves numeric markers by the index they carry, not citation order', () => {
    render(
      <MarkdownContent
        content={'Cites the second chunk first [ID:1] then the first [ID:0].'}
        loading={false}
        reference={buildReference()}
      />,
    );

    expect(chipTexts()).toEqual(['[1]', '[2]']);
    const popovers = popoverTexts();
    expect(popovers[0]).toContain('NIGHTINGALE_CHUNK_CONTENT');
    expect(popovers[1]).toContain('HAPPY_PRINCE_CHUNK_CONTENT');
  });

  it('keeps an unresolvable marker as literal text once loading finished', () => {
    const { container } = render(
      <MarkdownContent
        content={'A hallucinated source [ID:ffffffffffffffff] stays text.'}
        loading={false}
        reference={buildReference()}
      />,
    );

    expect(screen.queryByTestId('chip')).toBeNull();
    expect(container.textContent).toContain('[ID:ffffffffffffffff]');
  });

  it('renders the chip without popover while the reference is still streaming', () => {
    render(
      <MarkdownContent
        content={'Sources arriving [ID:b3e178620da1fc42] soon.'}
        loading={true}
        reference={undefined}
      />,
    );

    expect(chipTexts()).toEqual(['[1]']);
    expect(screen.queryByTestId('popover')).toBeNull();
  });

  it('downloads artifacts marked as attachments instead of opening their blob', async () => {
    const request = jest.requireMock('@/utils/request').default as jest.Mock;
    const { downloadFileFromBlob } = jest.requireMock('@/utils/file-util');
    request.mockResolvedValue({
      data: new Blob(['<script>window.pwned = true</script>'], {
        type: 'text/html',
      }),
      response: {
        headers: {
          get: (name: string) =>
            name === 'content-disposition' ? 'attachment' : null,
        },
      },
    });
    const open = jest.spyOn(window, 'open').mockImplementation(() => null);

    render(
      <MarkdownContent
        content={'[Download report](/api/v1/documents/artifact/report.html)'}
        loading={false}
        reference={undefined}
      />,
    );
    fireEvent.click(screen.getByRole('link', { name: 'Download report' }));

    await waitFor(() =>
      expect(downloadFileFromBlob).toHaveBeenCalledWith(
        expect.any(Blob),
        'report.html',
      ),
    );
    expect(request).toHaveBeenCalled();
    expect(open).not.toHaveBeenCalled();
  });
});
