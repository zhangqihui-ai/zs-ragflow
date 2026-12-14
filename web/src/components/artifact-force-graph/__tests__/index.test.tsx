import { act, fireEvent, render, screen } from '@testing-library/react';
import { createElement } from 'react';
import { getKnowledgeGraphNodeLabel } from '@/components/structure-graph/use-knowledge-graph-node-style';

import ArtifactForceGraph from '..';

const mockGraphRender = jest.fn();
const mockZoomToFit = jest.fn();
const mockZoom = jest.fn(() => 1);

jest.mock('react-force-graph-2d', () => {
  const ReactLib = jest.requireActual<typeof import('react')>('react');
  const MockForceGraph = ReactLib.forwardRef<
    { zoomToFit: typeof mockZoomToFit; zoom: typeof mockZoom },
    {
      graphData: { nodes: Array<{ description?: string }> };
      nodeLabel: (node: { description?: string }) => string;
    }
  >((props, ref) => {
    const { graphData, nodeLabel } = props;
    mockGraphRender(props);
    ReactLib.useImperativeHandle(ref, () => ({
      zoomToFit: mockZoomToFit,
      zoom: mockZoom,
    }));
    const label = nodeLabel(graphData.nodes[0]);
    if (!label) return null;

    // Match the graph library's HTML tooltip sink instead of rendering text.
    return ReactLib.createElement('div', {
      'data-testid': 'node-tooltip',
      dangerouslySetInnerHTML: { __html: label },
    });
  });
  MockForceGraph.displayName = 'MockForceGraph';
  return { __esModule: true, default: MockForceGraph };
});

jest.mock('../use-container-dimensions', () => ({
  useContainerDimensions: () => ({ width: 800, height: 600 }),
}));

jest.mock('../use-center-gravity', () => ({
  useCenterGravity: jest.fn(),
}));

jest.mock('react-i18next', () => ({
  useTranslation: () => ({ t: (key: string) => key }),
}));

function renderGraph(
  description: string,
  props: Pick<import('../types').ArtifactForceGraphProps, 'getNodeLabel'> = {},
) {
  return render(
    createElement(ArtifactForceGraph, {
      data: {
        entities: [
          {
            slug: 'entity/齿轮',
            name: '齿轮',
            aliases: [],
            description,
            type: 'entity',
            weight: 1,
          },
        ],
        relations: [],
      },
      ...props,
    }),
  );
}

describe('ArtifactForceGraph node tooltip', () => {
  it.each([
    ['HTML-like text', '<script>alert("bad")</script><b>齿轮</b> & text'],
    ['literal HTML entities', '&lt;b&gt;齿轮&lt;/b&gt; &amp;'],
    ['plain Chinese', '齿轮是海雾镇钟楼报时机械的核心零件。'],
  ])('shows %s as plain text', (_, description) => {
    renderGraph(description);

    const tooltip = screen.getByTestId('node-tooltip');
    expect(tooltip.textContent).toBe(description);
    expect(tooltip.querySelector('script, b')).toBeNull();
  });

  it('hides the tooltip for an empty description', () => {
    renderGraph('');

    expect(screen.queryByTestId('node-tooltip')).toBeNull();
  });

  it('escapes the type and description from a custom plain-text label once', () => {
    const type = '<img src=x onerror=alert(1)> &lt;type&gt;';
    const description = '<script>bad()</script> &amp; 齿轮';
    renderGraph(description, {
      getNodeLabel: (node) => getKnowledgeGraphNodeLabel({ ...node, type }),
    });

    const tooltip = screen.getByTestId('node-tooltip');
    expect(tooltip.textContent).toBe(`${type} · ${description}`);
    expect(tooltip.querySelector('img, script')).toBeNull();
  });

  it('shows the knowledge graph type even without a description', () => {
    renderGraph('', { getNodeLabel: getKnowledgeGraphNodeLabel });
    expect(screen.getByTestId('node-tooltip')).toHaveTextContent('entity');
  });

  it('keeps graph objects and fitting stable across label, pinned and hover changes', () => {
    mockZoomToFit.mockClear();
    const data: import('@/interfaces/database/dataset').IArtifactGraph = {
      entities: ['a', 'b', 'c'].map((slug) => ({
        slug,
        name: slug,
        aliases: [],
        description: slug,
        type: 'entity',
        weight: 1,
      })),
      relations: [{ from: 'a', to: 'b' }],
    };
    const getNodeColor = () => '#4e79a7';
    const { rerender } = render(
      <ArtifactForceGraph data={data} getNodeColor={getNodeColor} />,
    );
    const initial = mockGraphRender.mock.calls.at(-1)![0];
    const [a, b, c] = initial.graphData.nodes;
    act(() => initial.onEngineStop());
    expect(mockZoomToFit).toHaveBeenCalledTimes(1);

    rerender(
      <ArtifactForceGraph
        data={data}
        getNodeColor={getNodeColor}
        getNodeLabel={getKnowledgeGraphNodeLabel}
        highlightNodeId="a"
      />,
    );
    const pinned = mockGraphRender.mock.calls.at(-1)![0];
    expect(pinned.graphData).toBe(initial.graphData);
    expect(pinned.graphData.nodes[0]).toBe(a);
    expect(pinned.nodeColor(a)).toBe('#4e79a7');
    expect(pinned.nodeColor(b)).toBe('#4e79a7');
    expect(pinned.nodeColor(c)).toBe('#4e79a733');
    act(() => pinned.onEngineStop());
    expect(mockZoomToFit).toHaveBeenCalledTimes(1);

    act(() => pinned.onNodeHover(c));
    const hovered = mockGraphRender.mock.calls.at(-1)![0];
    expect(hovered.graphData).toBe(initial.graphData);
    expect(hovered.nodeColor(c)).toBe('#4e79a7');
    expect(hovered.nodeColor(a)).toBe('#4e79a733');
    act(() => hovered.onNodeHover(null));
    const restored = mockGraphRender.mock.calls.at(-1)![0];
    expect(restored.graphData).toBe(initial.graphData);
    expect(restored.nodeColor(a)).toBe('#4e79a7');
    expect(restored.nodeColor(c)).toBe('#4e79a733');
  });
});

it('groups parallel and opposite edges while keeping the underlying relations', () => {
  const entities = ['关胜', '宋江', '梁山泊'].map((name) => ({
    slug: name,
    name,
    aliases: [],
    description: '',
    type: '',
    weight: 1,
  }));
  const relations = [
    { from: '关胜', to: '宋江', type: 'part_of', source_chunk_ids: ['a'] },
    { from: '宋江', to: '关胜', type: 'part_of', source_chunk_ids: ['b'] },
    { from: '关胜', to: '梁山泊', type: 'located_in', source_chunk_ids: ['c'] },
    { from: '关胜', to: '梁山泊', type: 'part_of', source_chunk_ids: ['d'] },
  ];
  const onConnectionClick = jest.fn();
  const data = { entities, relations };
  const { rerender } = render(
    <ArtifactForceGraph data={data} onConnectionClick={onConnectionClick} />,
  );
  const overview = mockGraphRender.mock.calls.at(-1)?.[0];
  expect(overview.linkCanvasObject).toBeUndefined();
  expect(overview.onLinkClick).toBeUndefined();

  rerender(
    <ArtifactForceGraph
      data={data}
      highlightNodeId="关胜"
      onConnectionClick={onConnectionClick}
    />,
  );
  const focused = mockGraphRender.mock.calls.at(-1)?.[0];
  expect(focused.linkCanvasObjectMode()).toBe('after');
  expect(focused.graphData.links).toHaveLength(2);
  const [song, liangshan] = focused.graphData.links;
  expect(song.connection.bidirectional).toBe(true);
  expect(liangshan.connection.bidirectional).toBe(false);
  expect(focused.linkWidth(song)).toBe(1);
  expect(focused.linkLabel(song)).toContain('↔');
  expect(focused.linkLabel(liangshan)).not.toContain('located_in');
  for (const [link, expectedArrows] of [
    [song, 2],
    [liangshan, 1],
  ]) {
    const ctx = {
      lineWidth: 0,
      save: jest.fn(),
      restore: jest.fn(),
      beginPath: jest.fn(),
      moveTo: jest.fn(),
      lineTo: jest.fn(),
      stroke: jest.fn(),
    };
    link.source = { x: 0, y: 0 };
    link.target = { x: 100, y: 0 };
    focused.linkCanvasObject(link, ctx, 8);
    expect(ctx.moveTo).toHaveBeenCalledTimes(expectedArrows);
    expect(ctx.lineWidth).toBe(1 / 8);
  }
  focused.onLinkClick(liangshan);
  expect(onConnectionClick).toHaveBeenCalledWith(
    expect.objectContaining({ relations: relations.slice(2) }),
  );
});

it('combines legend filters and restores the full graph when the last type is cleared', () => {
  const entities = [
    { slug: 'guan', type: 'person' },
    { slug: 'song', type: ' PERSON ' },
    { slug: 'horse', type: 'product' },
  ].map((node) => ({
    ...node,
    name: node.slug,
    aliases: [],
    description: '',
    weight: 1,
  }));
  render(
    <ArtifactForceGraph
      data={{
        entities,
        relations: [
          { from: 'guan', to: 'song' },
          { from: 'guan', to: 'horse' },
        ],
      }}
      highlightNodeId="guan"
      showEntityLegend
      onConnectionClick={jest.fn()}
    />,
  );
  expect(screen.getAllByRole('button')).toHaveLength(2);
  expect(
    screen.getByText('knowledgeCompilation.graphNeighborhoodCount'),
  ).toBeInTheDocument();

  const product = screen.getByRole('button', {
    name: 'knowledgeCompilation.graphEntityTypes.product',
  });
  const person = screen.getByRole('button', {
    name: 'knowledgeCompilation.graphEntityTypes.person',
  });
  fireEvent.click(product);
  expect(product).toHaveAttribute('aria-pressed', 'true');
  expect(person).toHaveClass('opacity-55');
  const props = mockGraphRender.mock.calls.at(-1)?.[0];
  expect(
    props.graphData.nodes
      .filter(props.nodeVisibility)
      .map((node: { id: string }) => node.id),
  ).toEqual(['guan', 'horse']);
  expect(props.graphData.links.filter(props.linkVisibility)).toHaveLength(1);

  fireEvent.click(person);
  expect(person).toHaveAttribute('aria-pressed', 'true');
  expect(product).toHaveAttribute('aria-pressed', 'true');
  const combined = mockGraphRender.mock.calls.at(-1)?.[0];
  expect(combined.graphData.nodes.filter(combined.nodeVisibility)).toHaveLength(
    3,
  );
  expect(combined.graphData.links.filter(combined.linkVisibility)).toHaveLength(
    2,
  );
  fireEvent.click(product);
  expect(product).toHaveAttribute('aria-pressed', 'false');
  expect(product).toHaveClass('opacity-55');
  expect(person).toHaveAttribute('aria-pressed', 'true');
  const remaining = mockGraphRender.mock.calls.at(-1)?.[0];
  expect(
    remaining.graphData.links.filter(remaining.linkVisibility),
  ).toHaveLength(1);
  fireEvent.click(person);
  expect(product).not.toHaveClass('opacity-55');
  expect(mockGraphRender.mock.calls.at(-1)?.[0].nodeVisibility).toBeUndefined();
});

it('draws reciprocal Wiki links once and keeps pages with equal bare slugs separate', () => {
  const entities = [
    'entity/system/source',
    'entity/org/target',
    'concept/target',
  ].map((id) => ({
    graph_id: id,
    page_type: id.split('/')[0],
    slug: id.slice(id.indexOf('/') + 1),
    name: id,
    aliases: [],
    description: '',
    type: '',
    weight: 1,
  }));
  const relations = [
    {
      from: 'source',
      to: 'target',
      from_id: 'entity/system/source',
      to_id: 'entity/org/target',
    },
    {
      from: 'target',
      to: 'source',
      from_id: 'entity/org/target',
      to_id: 'entity/system/source',
    },
    {
      from: 'target',
      to: 'source',
      from_id: 'concept/target',
      to_id: 'entity/system/source',
    },
  ];
  const onConnectionClick = jest.fn();
  const { rerender } = render(
    <ArtifactForceGraph
      data={{ entities, relations }}
      getNodeId={(node) => node.graph_id ?? node.slug}
      highlightNodeId="entity/system/source"
      showLinkDirections
      showEntityLegend
      legendKind="wikiPage"
      onConnectionClick={onConnectionClick}
    />,
  );
  const props = mockGraphRender.mock.calls.at(-1)?.[0];
  expect(props.graphData.links).toHaveLength(2);
  const [mutual, incoming] = props.graphData.links;
  expect(mutual.target).toBe('entity/org/target');
  expect(mutual.connection.bidirectional).toBe(true);
  expect(incoming.source).toBe('concept/target');
  expect(incoming.connection.bidirectional).toBe(false);
  expect(props.linkCanvasObject).toBeDefined();
  const directionButton = (direction: string) =>
    screen.getByText(`knowledgeCompilation.wikiGraphDirection.${direction}`);
  expect(directionButton('all')).toHaveTextContent('(3)');
  expect(directionButton('in')).toHaveTextContent('(2)');
  expect(directionButton('out')).toHaveTextContent('(1)');
  fireEvent.click(
    screen.getByText('knowledgeCompilation.wikiGraphDirection.in'),
  );
  const incomingOnly = mockGraphRender.mock.calls.at(-1)?.[0];
  expect(
    incomingOnly.graphData.links.filter(incomingOnly.linkVisibility),
  ).toHaveLength(2);
  incomingOnly.onLinkClick(mutual);
  expect(onConnectionClick).toHaveBeenLastCalledWith(
    expect.objectContaining({
      from: 'entity/org/target',
      to: 'entity/system/source',
      bidirectional: false,
    }),
  );
  fireEvent.click(
    screen.getByText('knowledgeCompilation.wikiGraphDirection.out'),
  );
  const outgoingOnly = mockGraphRender.mock.calls.at(-1)?.[0];
  expect(
    outgoingOnly.graphData.links.filter(outgoingOnly.linkVisibility),
  ).toEqual([mutual]);
  fireEvent.click(
    screen.getByRole('button', {
      name: 'knowledgeCompilation.wikiGraphPageTypes.concept',
    }),
  );
  const noMatch = mockGraphRender.mock.calls.at(-1)?.[0];
  expect(noMatch.graphData.links.filter(noMatch.linkVisibility)).toEqual([]);
  expect(directionButton('all')).toHaveTextContent('(1)');
  expect(directionButton('in')).toHaveTextContent('(1)');
  expect(directionButton('out')).toHaveTextContent('(0)');
  fireEvent.click(
    screen.getByText('knowledgeCompilation.wikiGraphDirection.in'),
  );
  const filtered = mockGraphRender.mock.calls.at(-1)?.[0];
  expect(filtered.graphData.links.filter(filtered.linkVisibility)).toEqual([
    incoming,
  ]);
  filtered.onLinkClick(incoming);
  expect(onConnectionClick).toHaveBeenCalledWith(incoming.connection);

  fireEvent.click(
    screen.getByRole('button', {
      name: 'knowledgeCompilation.graphEntityTypes.org',
    }),
  );
  const combined = mockGraphRender.mock.calls.at(-1)?.[0];
  expect(combined.graphData.links.filter(combined.linkVisibility)).toEqual([
    mutual,
    incoming,
  ]);
  expect(directionButton('all')).toHaveTextContent('(3)');
  expect(directionButton('in')).toHaveTextContent('(2)');
  expect(directionButton('out')).toHaveTextContent('(1)');

  rerender(
    <ArtifactForceGraph
      data={{ entities, relations }}
      getNodeId={(node) => node.graph_id ?? node.slug}
      legendKind="wikiPage"
      onConnectionClick={onConnectionClick}
    />,
  );
  const overview = mockGraphRender.mock.calls.at(-1)?.[0];
  overview.onLinkClick(overview.graphData.links[0]);
  expect(onConnectionClick).toHaveBeenLastCalledWith(mutual.connection);
});
