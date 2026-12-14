/*
 *  Copyright 2026 The InfiniFlow Authors. All Rights Reserved.
 *
 *  Licensed under the Apache License, Version 2.0 (the "License");
 *  you may not use this file except in compliance with the License.
 *  You may obtain a copy of the License at
 *
 *      http://www.apache.org/licenses/LICENSE-2.0
 *
 *  Unless required by applicable law or agreed to in writing, software
 *  distributed under the License is distributed on an "AS IS" BASIS,
 *  WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
 *  See the License for the specific language governing permissions and
 *  limitations under the License.
 */

import {
  type IArtifactGraph,
  type IArtifactGraphEntity,
} from '@/interfaces/database/dataset';
import { ToggleGroup, ToggleGroupItem } from '@/components/ui/toggle-group';
import { cn } from '@/lib/utils';
import escape from 'lodash/escape';
import { memo, useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { useTranslation } from 'react-i18next';
import ForceGraph2D, { type ForceGraphMethods } from 'react-force-graph-2d';
import {
  getNodeColor as defaultGetNodeColor,
  getNodeRadius as defaultGetNodeRadius,
  DefaultLinkWidth,
  MinNodeRadius,
} from './node-style';
import {
  type ArtifactForceGraphProps,
  type ArtifactGraphLink,
  type ArtifactGraphNode,
} from './types';
import { useArtifactGraphData } from './use-artifact-graph-data';
import { useCenterGravity } from './use-center-gravity';
import { useContainerDimensions } from './use-container-dimensions';
import { useGraphHighlight } from './use-graph-highlight';
import { defaultMapNodeToValue, withAlpha } from './utils';
import { paintConnectionArrows } from './connection-arrows';
import { GraphEntityLegend } from './entity-legend';
import { getGraphEntityType, getWikiEntitySubtype } from './entity-type';
import { type GraphConnection } from './connections';

const defaultGetNodeId = (node: IArtifactGraphEntity) => node.slug;
/** Returns the entity description as the default plain-text tooltip. */
const defaultGetNodeLabel = (node: IArtifactGraphEntity) =>
  node.description ?? '';

const paintAfter = () => 'after' as const;
const EmptyEntityTypes: ReadonlySet<string> = new Set();
const WikiLinkDirections = ['all', 'in', 'out'] as const;
type WikiLinkDirection = (typeof WikiLinkDirections)[number];
const graphNodeKey = (node: ArtifactGraphNode) => node.graph_id ?? node.slug;

/**
 * Renders an interactive force graph with configurable node styles and labels.
 * Escapes tooltip text and coordinates zoom-to-fit, hover and pinned-node
 * highlighting, and mapped node-click callbacks.
 */
function ArtifactForceGraph<TNodeValue = IArtifactGraphEntity>({
  data,
  show = true,
  onNodeClick,
  onConnectionClick,
  selectedConnectionId,
  onClearConnection,
  showEntityLegend = false,
  legendKind = 'entity',
  showLinkDirections = false,
  countLabel,
  mapNodeToValue = defaultMapNodeToValue as (
    node: IArtifactGraphEntity,
  ) => TNodeValue,
  getNodeId = defaultGetNodeId,
  getNodeColor = defaultGetNodeColor,
  getNodeLabel = defaultGetNodeLabel,
  getNodeRadius = defaultGetNodeRadius,
  highlightNodeId,
  totalEntities,
  returnedEntities,
}: ArtifactForceGraphProps<TNodeValue>) {
  const { t } = useTranslation();
  const wiki = legendKind === 'wikiPage';
  const containerRef = useRef<HTMLDivElement>(null);
  const fgRef = useRef<ForceGraphMethods<ArtifactGraphNode> | undefined>(
    undefined,
  );
  const hasFittedRef = useRef(false);
  const dimensions = useContainerDimensions(containerRef, show);
  const hasDimensions = dimensions.width > 0 && dimensions.height > 0;

  const graphData = useArtifactGraphData({
    data,
    getNodeId,
    getNodeColor,
    getNodeRadius,
  });

  // Resolve the controlled id back to a node object reference (highlighting relies on the node's __neighbors/__links)
  const pinnedNode = useMemo(
    () =>
      highlightNodeId
        ? ((graphData.nodes.find((node) => node.id === highlightNodeId) ??
            null) as ArtifactGraphNode | null)
        : null,
    [graphData, highlightNodeId],
  );

  const {
    handleNodeHover,
    getNodeColor: nodeColor,
    getLinkColor,
    getLinkWidth,
    paintNode,
  } = useGraphHighlight(containerRef, pinnedNode);

  const [hoveredLink, setHoveredLink] = useState<ArtifactGraphLink | null>(
    null,
  );
  const focusedLinks = useMemo(
    () =>
      new Set(
        onConnectionClick || showLinkDirections
          ? pinnedNode?.__links
          : undefined,
      ),
    [onConnectionClick, pinnedNode, showLinkDirections],
  );
  const [directionFilter, setDirectionFilter] = useState<{
    data?: IArtifactGraph;
    direction: WikiLinkDirection;
  }>();
  const direction =
    wiki && pinnedNode && directionFilter?.data === data
      ? (directionFilter?.direction ?? 'all')
      : 'all';
  const directionalLinks = useMemo(() => {
    if (direction === 'all' || !pinnedNode) return undefined;
    const root = graphNodeKey(pinnedNode);
    const links = new Map<ArtifactGraphLink, GraphConnection>();
    for (const link of focusedLinks) {
      const relations = link.connection.relations.filter(
        (relation) =>
          (direction === 'in' ? relation.to : relation.from) === root,
      );
      if (!relations.length) continue;
      const [{ from, to }] = relations;
      links.set(link, {
        ...link.connection,
        from,
        to,
        relations,
        bidirectional: false,
      });
    }
    return links;
  }, [direction, focusedLinks, pinnedNode]);
  const directionalNodes = useMemo(() => {
    if (!directionalLinks || !pinnedNode) return undefined;
    const nodes = new Set([graphNodeKey(pinnedNode)]);
    for (const connection of directionalLinks.values()) {
      nodes.add(connection.from);
      nodes.add(connection.to);
    }
    return nodes;
  }, [directionalLinks, pinnedNode]);
  const getDisplayedLink = (link: ArtifactGraphLink): ArtifactGraphLink => {
    const connection = directionalLinks?.get(link);
    if (!connection) return link;
    const reversed = connection.from !== link.connection.from;
    return {
      connection,
      source: reversed ? link.target : link.source,
      target: reversed ? link.source : link.target,
    };
  };
  const handleSelectDirection = (value: string) => {
    const selected = WikiLinkDirections.find((option) => option === value);
    if (!selected) return;
    setDirectionFilter({ data, direction: selected });
    setHoveredLink(null);
    onClearConnection?.();
  };
  const canInteractWithLink = (link: ArtifactGraphLink) =>
    focusedLinks.has(link) || (wiki && !pinnedNode);
  const selectedLink = useMemo(
    () =>
      (pinnedNode?.__links ?? (wiki ? graphData.links : [])).find(
        (link) => link.connection.id === selectedConnectionId,
      ),
    [graphData.links, pinnedNode, selectedConnectionId, wiki],
  );
  const { entityTypes, wikiEntitySubtypes } = useMemo(() => {
    const types = new Map<string, string>();
    const subtypes = new Map<string, string>();
    if (showEntityLegend) {
      for (const node of graphData.nodes) {
        types.set(
          getGraphEntityType(wiki ? node.page_type : node.type),
          node.__color,
        );
        const subtype = wiki ? getWikiEntitySubtype(node) : undefined;
        if (subtype) subtypes.set(subtype, node.__color);
      }
    }
    return { entityTypes: types, wikiEntitySubtypes: subtypes };
  }, [graphData.nodes, showEntityLegend, wiki]);
  const [typeFilter, setTypeFilter] = useState<{
    data?: IArtifactGraph;
    types: ReadonlySet<string>;
    subtypes?: ReadonlySet<string>;
  }>();
  const activeTypes =
    showEntityLegend && typeFilter && typeFilter.data === data
      ? typeFilter.types
      : EmptyEntityTypes;
  const activeSubtypes =
    wiki && typeFilter?.data === data
      ? (typeFilter?.subtypes ?? EmptyEntityTypes)
      : EmptyEntityTypes;
  const nodesMatchingType = useMemo(
    () =>
      activeTypes.size
        ? new Set(
            graphData.nodes
              .filter((node) => {
                if (node === pinnedNode) return true;
                const type = getGraphEntityType(
                  wiki ? node.page_type : node.type,
                );
                if (!activeTypes.has(type)) return false;
                return (
                  type !== 'entity' ||
                  !activeSubtypes.size ||
                  activeSubtypes.has(getWikiEntitySubtype(node) ?? '')
                );
              })
              .map(graphNodeKey),
          )
        : undefined,
    [activeTypes, activeSubtypes, graphData.nodes, pinnedNode, wiki],
  );
  const visibleSlugs = useMemo(
    () =>
      nodesMatchingType && directionalNodes
        ? new Set(
            [...directionalNodes].filter((id) => nodesMatchingType.has(id)),
          )
        : (nodesMatchingType ?? directionalNodes),
    [nodesMatchingType, directionalNodes],
  );
  const directionCounts = useMemo(() => {
    const counts = { all: 0, in: 0, out: 0 };
    if (!wiki || !pinnedNode) return counts;
    const root = graphNodeKey(pinnedNode);
    for (const { connection } of focusedLinks) {
      if (
        nodesMatchingType &&
        !(
          nodesMatchingType.has(connection.from) &&
          nodesMatchingType.has(connection.to)
        )
      ) {
        continue;
      }
      for (const relation of connection.relations) {
        if (relation.to === root) counts.in++;
        if (relation.from === root) counts.out++;
        counts.all++;
      }
    }
    return counts;
  }, [focusedLinks, nodesMatchingType, pinnedNode, wiki]);
  const isNodeVisible = (node: ArtifactGraphNode) =>
    !visibleSlugs || visibleSlugs.has(graphNodeKey(node));
  const isLinkVisible = (link: ArtifactGraphLink) =>
    (!directionalLinks || directionalLinks.has(link)) &&
    (!visibleSlugs ||
      (visibleSlugs.has(link.connection.from) &&
        visibleSlugs.has(link.connection.to)));
  const selectedLinkHidden = Boolean(
    selectedLink && !isLinkVisible(selectedLink),
  );
  // Related-entity search can select a connection outside the current filter.
  useEffect(() => {
    if (selectedLinkHidden) setTypeFilter(undefined);
  }, [selectedLinkHidden]);
  const handleSelectType = (type: string) => {
    setTypeFilter((current) => {
      const types = new Set(
        current?.data === data ? current?.types : undefined,
      );
      if (types.has(type)) types.delete(type);
      else types.add(type);
      return types.size
        ? {
            data,
            types,
            subtypes:
              types.has('entity') && current?.data === data
                ? current?.subtypes
                : undefined,
          }
        : undefined;
    });
    setHoveredLink(null);
    onClearConnection?.();
  };
  const handleSelectSubtype = (type: string) => {
    setTypeFilter((current) => {
      const filter = current?.data === data ? current : undefined;
      const types = new Set(filter?.types);
      const subtypes = new Set(filter?.subtypes);
      types.add('entity');
      if (subtypes.has(type)) subtypes.delete(type);
      else subtypes.add(type);
      return { data, types, subtypes };
    });
    setHoveredLink(null);
    onClearConnection?.();
  };
  const activeLink =
    selectedLink ??
    (hoveredLink &&
    canInteractWithLink(hoveredLink) &&
    isLinkVisible(hoveredLink)
      ? hoveredLink
      : null);
  const inActivePair = (node: ArtifactGraphNode) =>
    !activeLink ||
    graphNodeKey(node) === activeLink.connection.from ||
    graphNodeKey(node) === activeLink.connection.to;
  const getVisibleNodeColor = (node: ArtifactGraphNode) =>
    inActivePair(node) ? nodeColor(node) : withAlpha(nodeColor(node), 0.24);
  const paintVisibleNode = (
    node: ArtifactGraphNode,
    ctx: CanvasRenderingContext2D,
    scale: number,
  ) => {
    ctx.save();
    if (!inActivePair(node)) ctx.globalAlpha *= 0.24;
    paintNode(node, ctx, scale);
    ctx.restore();
  };
  const getVisibleLinkColor = (link: ArtifactGraphLink) => {
    const color = getLinkColor(link);
    if (wiki && link === activeLink) {
      return (
        (containerRef.current &&
          getComputedStyle(containerRef.current)
            .getPropertyValue('--artifact-entity-accent')
            .trim()) ||
        color
      );
    }
    if (wiki && !pinnedNode) return withAlpha(color, activeLink ? 0.16 : 0.48);
    return activeLink && link !== activeLink ? withAlpha(color, 0.15) : color;
  };
  const getVisibleLinkWidth = (link: ArtifactGraphLink) =>
    link === activeLink
      ? 1.5
      : focusedLinks.has(link)
        ? DefaultLinkWidth
        : getLinkWidth(link);
  const getLoopCurvature = (link: ArtifactGraphLink) =>
    link.connection.from === link.connection.to ? 0.5 : 0;
  const getLoopArrowLength = (link: ArtifactGraphLink) =>
    focusedLinks.has(link) && getLoopCurvature(link)
      ? 7 / (fgRef.current?.zoom() || 1)
      : 0;
  const paintLink = (
    link: ArtifactGraphLink,
    ctx: CanvasRenderingContext2D,
    scale: number,
  ) => {
    if (focusedLinks.has(link) || (wiki && link === activeLink)) {
      paintConnectionArrows(
        getDisplayedLink(link),
        ctx,
        scale,
        getVisibleLinkColor(link),
      );
    }
  };
  const handleLinkClick = (link: ArtifactGraphLink) => {
    if (canInteractWithLink(link) && isLinkVisible(link))
      onConnectionClick?.(directionalLinks?.get(link) ?? link.connection);
  };
  const relationCount = [...focusedLinks].reduce(
    (total, link) => total + link.connection.relations.length,
    0,
  );
  const summary =
    onConnectionClick && pinnedNode
      ? t('knowledgeCompilation.graphNeighborhoodCount', {
          neighbors: new Set(pinnedNode.__neighbors).size,
          edges: relationCount,
        })
      : t(
          showEntityLegend
            ? wiki
              ? 'knowledgeCompilation.wikiGraphOverviewCount'
              : 'knowledgeCompilation.graphOverviewCount'
            : 'knowledgeCompilation.graphEntityCount',
          {
            returned: returnedEntities ?? graphData.nodes.length,
            total: totalEntities ?? graphData.nodes.length,
            edges: showEntityLegend
              ? graphData.links.reduce(
                  (total, link) => total + link.connection.relations.length,
                  0,
                )
              : 0,
          },
        );
  const visibleSummary = visibleSlugs
    ? t(
        wiki
          ? 'knowledgeCompilation.wikiGraphVisibleCount'
          : 'knowledgeCompilation.graphVisibleCount',
        {
          nodes: visibleSlugs.size,
          edges: graphData.links.reduce(
            (total, link) =>
              isLinkVisible(link)
                ? total +
                  (directionalLinks?.get(link) ?? link.connection).relations
                    .length
                : total,
            0,
          ),
        },
      )
    : undefined;

  useEffect(() => {
    hasFittedRef.current = false;
  }, [graphData]);

  useCenterGravity(fgRef, hasDimensions);

  const handleEngineStop = useCallback(() => {
    if (!hasFittedRef.current && fgRef.current) {
      fgRef.current.zoomToFit(400);
      hasFittedRef.current = true;
    }
  }, []);

  const handleNodeClick = useCallback(
    (node: IArtifactGraphEntity) => {
      onNodeClick?.(mapNodeToValue(node));
    },
    [onNodeClick, mapNodeToValue],
  );

  const nodeVal = useCallback(
    (node: ArtifactGraphNode) => node.__radius ?? MinNodeRadius,
    [],
  );

  /** Escapes plain-text node labels for ForceGraph's HTML tooltip renderer. */
  const getEscapedNodeLabel = useCallback(
    (node: ArtifactGraphNode) => escape(getNodeLabel(node)),
    [getNodeLabel],
  );

  const getLinkLabel = (link: ArtifactGraphLink) => {
    if (!onConnectionClick && !showLinkDirections)
      return escape(link.connection.relations[0]?.type ?? '');
    if (!canInteractWithLink(link)) return '';
    link = getDisplayedLink(link);
    const { from, to, bidirectional, relations } = link.connection;
    const sourceName =
      typeof link.source === 'object' ? link.source.name : from;
    const targetName = typeof link.target === 'object' ? link.target.name : to;
    const count = t('knowledgeCompilation.graphConnectionCount', {
      count: relations.length,
    });
    return escape(
      `${sourceName} ${bidirectional ? '↔' : '→'} ${targetName} · ${count}`,
    );
  };

  return (
    <div
      ref={containerRef}
      className={cn('relative flex-1 min-h-0 h-full', !show && 'hidden')}
    >
      {hasDimensions && (
        <ForceGraph2D
          ref={fgRef}
          width={dimensions.width}
          height={dimensions.height}
          graphData={graphData}
          nodeRelSize={1}
          nodeColor={getVisibleNodeColor}
          nodeVisibility={visibleSlugs ? isNodeVisible : undefined}
          nodeVal={nodeVal}
          cooldownTicks={100}
          nodeLabel={getEscapedNodeLabel}
          autoPauseRedraw={false}
          onEngineStop={handleEngineStop}
          onNodeClick={handleNodeClick}
          onNodeHover={handleNodeHover}
          nodeCanvasObject={paintVisibleNode}
          nodeCanvasObjectMode={paintAfter}
          linkColor={getVisibleLinkColor}
          linkVisibility={visibleSlugs ? isLinkVisible : undefined}
          linkWidth={getVisibleLinkWidth}
          linkLabel={getLinkLabel}
          linkCurvature={getLoopCurvature}
          linkDirectionalArrowLength={getLoopArrowLength}
          linkDirectionalArrowRelPos={0.72}
          linkCanvasObjectMode={paintAfter}
          linkCanvasObject={
            focusedLinks.size || (wiki && activeLink) ? paintLink : undefined
          }
          linkHoverPrecision={4}
          onLinkHover={focusedLinks.size || wiki ? setHoveredLink : undefined}
          onBackgroundClick={onClearConnection}
          onLinkClick={
            onConnectionClick && (focusedLinks.size || wiki)
              ? handleLinkClick
              : undefined
          }
        />
      )}
      {showEntityLegend && entityTypes.size > 0 ? (
        <GraphEntityLegend
          kind={legendKind}
          types={entityTypes}
          activeTypes={activeTypes}
          entitySubtypes={
            wikiEntitySubtypes.size
              ? {
                  types: wikiEntitySubtypes,
                  activeTypes: activeSubtypes,
                  onSelect: handleSelectSubtype,
                }
              : undefined
          }
          summary={countLabel ?? summary}
          visibleSummary={visibleSummary}
          controls={
            wiki &&
            pinnedNode && (
              <ToggleGroup
                type="single"
                size="sm"
                variant="outline"
                aria-label={t('knowledgeCompilation.wikiGraphDirections')}
                value={direction}
                onValueChange={handleSelectDirection}
                className="mb-1 w-full"
              >
                {WikiLinkDirections.map((option) => (
                  <ToggleGroupItem
                    key={option}
                    value={option}
                    className="h-6 px-1.5 text-xs"
                  >
                    {t(`knowledgeCompilation.wikiGraphDirection.${option}`)}
                    <span className="tabular-nums">
                      ({directionCounts[option]})
                    </span>
                  </ToggleGroupItem>
                ))}
              </ToggleGroup>
            )
          }
          onSelectType={handleSelectType}
        />
      ) : (
        ((onConnectionClick && pinnedNode) ||
          (totalEntities !== undefined && returnedEntities !== undefined)) && (
          <div
            className="pointer-events-none absolute top-2 right-2 z-10 rounded-md border border-border-button bg-bg-card px-2 py-1 text-xs text-text-secondary"
            aria-live="polite"
          >
            {countLabel ?? summary}
          </div>
        )
      )}
    </div>
  );
}

const MemoizedArtifactForceGraph = memo(ArtifactForceGraph) as <
  TNodeValue = IArtifactGraphEntity,
>(
  props: ArtifactForceGraphProps<TNodeValue>,
) => React.ReactElement;

export { MemoizedArtifactForceGraph as ArtifactForceGraph };
export default MemoizedArtifactForceGraph;
