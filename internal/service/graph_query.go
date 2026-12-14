package service

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"ragflow/internal/agentic_rag"
	"ragflow/internal/engine"
	"ragflow/internal/engine/types"
)

const (
	graphAliasScanLimit = 20000
	graphPathReadLimit  = 48
	graphEvidenceLimit  = 6
)

// NewGraphQueryService uses the same projected entities and edges as the
// knowledge artifacts page. Exploratory walks and outlines use the KG adapter.
func NewGraphQueryService(docEngine engine.DocEngine) agentic_rag.KgService {
	return graphQueryService{KgAdapter: agentic_rag.NewKgAdapter(docEngine)}
}

type graphQueryService struct {
	*agentic_rag.KgAdapter
}

func graphNameRank(node StructureGraphNode, query string) int {
	key := normalizeEndpointKey(query)
	if key == "" {
		return 0
	}
	name := graphStr(node["name"])
	if normalizeEndpointKey(name) == key {
		return 3
	}
	aliases, _ := node["aliases"].([]string)
	for _, alias := range aliases {
		if normalizeEndpointKey(alias) == key {
			return 2
		}
	}
	if nameMatchesQuery(node, key) {
		return 1
	}
	return 0
}

// readGraphEdges returns incident edges in deterministic order. The extra row
// detects a truncated neighborhood even if the engine bounds its hit count.
func readGraphEdges(ctx context.Context, tenantID, datasetID string, scope map[string]interface{}, name, direction, relationType string) ([]StructureGraphRelation, bool, error) {
	terms := endpointTerms(name)
	if len(terms) == 0 {
		return nil, true, nil
	}
	var edges []StructureGraphRelation
	seen := map[[3]string]int{}
	complete := true
	for _, endpoint := range []struct{ field, direction string }{
		{"from_entity_kwd", "out"}, {"to_entity_kwd", "in"},
	} {
		if direction != "" && direction != "both" && direction != endpoint.direction {
			continue
		}
		filter := copyFilter(scope)
		filter["knowledge_graph_kwd"] = []string{"relation"}
		filter[endpoint.field] = terms
		const pageSize = 512
		order := (&types.OrderByExpr{}).Asc("id")
		var count int64
		for offset := 0; offset <= graphExpansionCap; offset += pageSize {
			limit := min(pageSize, graphExpansionCap+1-offset)
			rows, total, err := graphRowSearch(ctx, tenantID, datasetID, graphRelationFields, filter, order, offset, limit, nil)
			if err != nil {
				return nil, false, err
			}
			if offset == 0 {
				count = total
			}
			remaining := max(int64(0), total-int64(offset))
			complete = complete && total == count && int64(len(rows)) == min(remaining, int64(limit))
			if offset+len(rows) > graphExpansionCap || total > int64(graphExpansionCap) {
				complete = false
			}
			for _, id := range sortedKeys(rows)[:min(len(rows), graphExpansionCap-offset)] {
				row := rows[id]
				edge := projectRelation(row)
				if edge == nil {
					complete = false
					continue
				}
				from, to := normalizeEndpointKey(graphStr(edge["from"])), normalizeEndpointKey(graphStr(edge["to"]))
				if (endpoint.direction == "out" && from != normalizeEndpointKey(name)) ||
					(endpoint.direction == "in" && to != normalizeEndpointKey(name)) {
					complete = false
					continue
				}
				kind := normalizeEndpointKey(graphStr(edge["type"]))
				if relationType != "" && kind != normalizeEndpointKey(relationType) {
					continue
				}
				key := [3]string{from, to, kind}
				chunks := graphSourceChunkIDs(graphLoadPayload(row), row)
				if index, ok := seen[key]; ok {
					prior, _ := edges[index]["source_chunk_ids"].([]string)
					edges[index]["source_chunk_ids"] = sortedUnique(append(prior, chunks...))
					priorDocs, _ := edges[index]["source_doc_ids"].([]string)
					docs, _ := edge["source_doc_ids"].([]string)
					edges[index]["source_doc_ids"] = sortedUnique(append(priorDocs, docs...))
					continue
				}
				edge["source_chunk_ids"] = chunks
				seen[key] = len(edges)
				edges = append(edges, edge)
			}
			if len(rows) < limit || int64(offset+limit) >= total {
				break
			}
		}
	}
	return edges, complete, nil
}

func graphNeighbor(edge StructureGraphRelation, origin string) string {
	if normalizeEndpointKey(graphStr(edge["from"])) == normalizeEndpointKey(origin) {
		return graphStr(edge["to"])
	}
	return graphStr(edge["from"])
}

// readGraphNeighborTypes resolves endpoints against the same dataset,
// template, and document scope as the relations.
func readGraphNeighborTypes(ctx context.Context, tenantID, datasetID string, scope map[string]interface{}, names []string, entityType string) (map[string]bool, bool, error) {
	matched := make(map[string]bool)
	complete := true
	filter := copyFilter(scope)
	filter["knowledge_graph_kwd"] = []string{"entity"}
	const batchSize = 128
	order := (&types.OrderByExpr{}).Asc("id")
	for batch := range slices.Chunk(names, batchSize) {
		terms := make([]string, 0, 2*len(batch))
		for _, name := range batch {
			terms = append(terms, endpointTerms(name)...)
		}
		filter["name_kwd"] = sortedUnique(terms)
		for offset := 0; ; offset += batchSize {
			rows, total, err := graphRowSearch(ctx, tenantID, datasetID, graphEntityFields, filter, order, offset, batchSize, nil)
			if err != nil {
				return nil, false, err
			}
			if int64(len(rows)) != min(int64(batchSize), max(total-int64(offset), 0)) {
				complete = false
				break
			}
			for _, row := range rows {
				node := projectEntity(row)
				if node == nil {
					complete = false
					continue
				}
				if strings.EqualFold(graphStr(node["type"]), entityType) {
					matched[normalizeEndpointKey(graphStr(node["name"]))] = true
				}
			}
			if int64(offset+len(rows)) >= total {
				break
			}
		}
	}
	return matched, complete, nil
}

type graphSeeds struct {
	scope         map[string]interface{}
	start, target map[string]StructureGraphNode
}

func findGraphSeeds(ctx context.Context, tenantID, datasetID string, req agentic_rag.KgExploreRequest) (map[string]*graphSeeds, bool, error) {
	scope := map[string]interface{}{
		"scope_kwd":           []string{"dataset"},
		"compile_kwd":         []string{"graph"},
		"knowledge_graph_kwd": []string{"entity"},
	}
	if len(req.DocScope) > 0 {
		scope["scope_kwd"] = []string{"doc"}
		scope["doc_id"] = req.DocScope
	}
	fields := append(append([]string{}, graphEntityFields...), "compilation_template_ids", "compile_kwd")
	order := (&types.OrderByExpr{}).Asc("id")
	names := append(endpointTerms(req.Entity), endpointTerms(req.Target)...)
	exact := copyFilter(scope)
	exact["name_kwd"] = sortedUnique(names)
	rows, total, err := graphRowSearch(ctx, tenantID, datasetID, fields, exact, order, 0, graphAliasScanLimit+1, nil)
	if err != nil {
		return nil, false, err
	}
	complete := int64(len(rows)) == total && len(rows) <= graphAliasScanLimit
	byTemplate := make(map[string]*graphSeeds)
	var startFound, targetFound bool
	add := func(rows map[string]map[string]interface{}, rank int, addStart, addTarget bool) {
		for _, id := range sortedKeys(rows)[:min(len(rows), graphAliasScanLimit)] {
			row := rows[id]
			node := projectEntity(row)
			if node == nil {
				continue
			}
			start := addStart && graphNameRank(node, req.Entity) == rank
			target := addTarget && req.Target != "" && graphNameRank(node, req.Target) == rank
			if !start && !target {
				continue
			}
			bucket, bucketScope := resolveGraphBucket(row, nil, "")
			templateID := graphStr(bucket["template_id"])
			seeds := byTemplate[templateID]
			if seeds == nil {
				for _, field := range []string{"scope_kwd", "compile_kwd", "doc_id"} {
					if value, ok := scope[field]; ok {
						bucketScope[field] = value
					}
				}
				seeds = &graphSeeds{scope: bucketScope, start: make(map[string]StructureGraphNode), target: make(map[string]StructureGraphNode)}
				byTemplate[templateID] = seeds
			}
			key := normalizeEndpointKey(graphStr(node["name"]))
			if start {
				startFound = true
				seeds.start[key] = node
			}
			if target {
				targetFound = true
				seeds.target[key] = node
			}
		}
	}
	add(rows, 3, true, true)
	if !startFound || (req.Target != "" && !targetFound) {
		// Aliases live in the stored entity payload, including historical rows.
		// Exact names are preferred. A bounded scan can provide candidates, but
		// cannot certify a unique alias if part of the scanned scope is missing.
		rows, total, err = graphRowSearch(ctx, tenantID, datasetID, fields, scope, order, 0, graphAliasScanLimit+1, nil)
		if err != nil {
			return nil, false, err
		}
		complete = complete && int64(len(rows)) == total && len(rows) <= graphAliasScanLimit
		add(rows, 3, !startFound, !targetFound)
		add(rows, 2, !startFound, !targetFound)
	}
	return byTemplate, complete, nil
}

func (s graphQueryService) Explore(ctx context.Context, req agentic_rag.KgExploreRequest) (agentic_rag.KgExploreResult, error) {
	if req.Operation == "" || req.Operation == "explore" {
		return s.KgAdapter.Explore(ctx, req)
	}
	result := agentic_rag.KgExploreResult{Operation: req.Operation}
	tenants := agentic_rag.DatasetTenants(ctx, req.DatasetIDs)
	for _, datasetID := range sortedUnique(req.DatasetIDs) {
		tenantID := tenants[datasetID]
		if tenantID == "" {
			return result, fmt.Errorf("cannot resolve the graph's dataset owner")
		}
		templates, complete, err := findGraphSeeds(ctx, tenantID, datasetID, req)
		if err != nil {
			return result, err
		}
		if len(templates) == 0 {
			result.Matches = append(result.Matches, agentic_rag.GraphMatch{DatasetID: datasetID, Status: graphStatus(complete, "not_found"), Complete: complete})
		}
		for _, templateID := range sortedKeys(templates) {
			seeds := templates[templateID]
			read := func(name string) ([]StructureGraphRelation, bool, error) {
				return readGraphEdges(ctx, tenantID, datasetID, seeds.scope, name, req.Direction, req.RelationType)
			}
			readTypes := func(names []string) (map[string]bool, bool, error) {
				return readGraphNeighborTypes(ctx, tenantID, datasetID, seeds.scope, names, req.EntityType)
			}
			match, err := queryGraph(req, seeds, complete, read, readTypes)
			if err != nil {
				return result, err
			}
			match.DatasetID, match.TemplateID = datasetID, templateID
			result.Matches = append(result.Matches, match)
		}
		// Fairly take one source per result edge before taking additional
		// excerpts. Keep the citation payload bounded independently of counts.
		for _, match := range result.Matches {
			if match.DatasetID == datasetID && match.RelationPage > 0 {
				result.Passages = append(result.Passages, s.loadRelationPagePassages(ctx, datasetID, match.Relations)...)
				continue
			}
			if match.DatasetID != datasetID || len(result.Passages) >= graphEvidenceLimit {
				continue
			}
			var firstChunks, moreChunks []string
			for _, relation := range match.Relations {
				if len(relation.SourceChunkIDs) > 0 {
					firstChunks = append(firstChunks, relation.SourceChunkIDs[0])
					moreChunks = append(moreChunks, relation.SourceChunkIDs[1:]...)
				}
			}
			chunks := append(firstChunks, moreChunks...)
			result.Passages = append(result.Passages, s.LoadGraphPassages(ctx, datasetID, chunks, graphEvidenceLimit-len(result.Passages))...)
		}
	}
	return result, nil
}

// Resolve one original excerpt for each edge on an explicitly requested page.
// A shared chunk is returned once and can back several edges.
func (s graphQueryService) loadRelationPagePassages(ctx context.Context, datasetID string, relations []agentic_rag.KgRelation) []agentic_rag.KgPassage {
	var ids []string
	for _, edge := range relations {
		ids = append(ids, edge.SourceChunkIDs...)
	}
	available := make(map[string]agentic_rag.KgPassage)
	for batch := range slices.Chunk(sortedUnique(ids), 128) {
		for _, passage := range s.LoadGraphPassages(ctx, datasetID, batch, len(batch)) {
			available[passage.ChunkID] = passage
		}
	}
	var passages []agentic_rag.KgPassage
	emitted := make(map[string]bool)
	for _, edge := range relations {
		for _, id := range edge.SourceChunkIDs {
			if passage, ok := available[id]; ok {
				if !emitted[id] {
					emitted[id] = true
					passages = append(passages, passage)
				}
				break
			}
		}
	}
	return passages
}

type graphEdgeReader func(name string) ([]StructureGraphRelation, bool, error)
type graphTypeReader func(names []string) (map[string]bool, bool, error)

func queryGraph(req agentic_rag.KgExploreRequest, seeds *graphSeeds, complete bool, read graphEdgeReader, readTypes graphTypeReader) (agentic_rag.GraphMatch, error) {
	match := agentic_rag.GraphMatch{Complete: complete, Status: graphStatus(complete, "ok"), EntityType: req.EntityType}
	if len(seeds.start) > 1 || len(seeds.target) > 1 {
		match.Status = "ambiguous"
		for _, candidates := range []map[string]StructureGraphNode{seeds.start, seeds.target} {
			for _, key := range sortedKeys(candidates) {
				match.Names = append(match.Names, graphStr(candidates[key]["name"]))
			}
		}
		return match, nil
	}
	if len(seeds.start) == 0 || (req.Target != "" && len(seeds.target) == 0) {
		match.Status = graphStatus(complete, "not_found")
		return match, nil
	}
	start := graphStr(seeds.start[sortedKeys(seeds.start)[0]]["name"])
	var target string
	if req.Target != "" {
		target = graphStr(seeds.target[sortedKeys(seeds.target)[0]]["name"])
	}
	match.Entities = append(match.Entities, agentic_rag.KgEntity{Name: start})
	if target != "" {
		match.Entities = append(match.Entities, agentic_rag.KgEntity{Name: target})
	}
	var edges []StructureGraphRelation
	if req.Operation == "path" {
		hops := req.MaxHops
		if hops == 0 {
			hops = 3
		}
		names, path, finished, err := findGraphPath(start, target, hops, read)
		if err != nil {
			return match, err
		}
		match.Complete = complete && finished
		match.Names, edges = names, path
		match.Status = graphStatus(match.Complete, "ok")
		if len(names) == 0 {
			match.Status = graphStatus(match.Complete, "no_path")
		}
	} else {
		neighbors, firstComplete, err := graphNeighbors(start, read)
		if err != nil {
			return match, err
		}
		match.Complete = complete && firstComplete
		if req.Operation == "common" {
			other, secondComplete, err := graphNeighbors(target, read)
			if err != nil {
				return match, err
			}
			match.Complete = match.Complete && secondComplete
			for key, incident := range neighbors {
				if len(other[key]) == 0 {
					delete(neighbors, key)
				} else {
					neighbors[key] = append(incident, other[key]...)
				}
			}
		}
		keys := sortedKeys(neighbors)
		if req.EntityType != "" {
			names := make([]string, 0, len(keys))
			for _, key := range keys {
				names = append(names, graphNeighbor(neighbors[key][0], start))
			}
			matched, typeComplete, err := readTypes(names)
			if err != nil {
				return match, err
			}
			match.Complete = match.Complete && typeComplete
			keys = slices.DeleteFunc(keys, func(key string) bool { return !matched[key] })
		}
		if match.Complete {
			count := len(keys)
			match.NeighborCount = &count
		}
		if req.Operation == "neighbors" || req.Operation == "common" {
			for _, key := range keys {
				match.RelationCount += len(neighbors[key])
			}
			if req.RelationPage == 0 && match.RelationCount > 0 {
				match.NextRelationPage = 1
			}
		}
		if req.RelationPage > 0 {
			for _, key := range keys {
				edges = append(edges, neighbors[key]...)
			}
			match.RelationPage = req.RelationPage
			pageSize := req.RelationPageSize
			if pageSize <= 0 {
				pageSize = agentic_rag.GraphDefaultRelationPageSize
			}
			pageSize = min(pageSize, agentic_rag.GraphMaxRelationPageSize)
			if req.RelationPage-1 > len(edges)/pageSize {
				edges = nil
			} else {
				offset := (req.RelationPage - 1) * pageSize
				end := min(offset+pageSize, len(edges))
				if end < len(edges) {
					match.NextRelationPage = req.RelationPage + 1
				}
				edges = edges[offset:end]
			}
			keys = nil
		} else if req.Operation == "neighbors" || req.Operation == "common" {
			match.Page = max(1, req.Page)
			pageSize := req.PageSize
			if pageSize <= 0 {
				pageSize = agentic_rag.GraphDefaultPageSize
			}
			pageSize = min(pageSize, agentic_rag.GraphMaxPageSize)
			// Bound the page number before multiplying so an out-of-range
			// request produces an empty page without overflowing.
			if match.Page-1 > len(keys)/pageSize {
				keys = nil
			} else {
				start := (match.Page - 1) * pageSize
				end := min(start+pageSize, len(keys))
				if end < len(keys) {
					match.NextPage = match.Page + 1
				}
				keys = keys[start:end]
			}
		}
		for _, key := range keys {
			incident := neighbors[key]
			match.Names = append(match.Names, graphNeighbor(incident[0], start))
			edges = append(edges, incident...)
		}
		match.Status = graphStatus(match.Complete, "ok")
	}
	for _, edge := range edges {
		chunks, _ := edge["source_chunk_ids"].([]string)
		match.Relations = append(match.Relations, agentic_rag.KgRelation{
			From: graphStr(edge["from"]), To: graphStr(edge["to"]), Type: graphStr(edge["type"]), SourceChunkIDs: chunks,
		})
	}
	return match, nil
}

func graphStatus(complete bool, status string) string {
	if !complete {
		return "partial"
	}
	return status
}

func graphNeighbors(name string, read graphEdgeReader) (map[string][]StructureGraphRelation, bool, error) {
	edges, complete, err := read(name)
	neighbors := make(map[string][]StructureGraphRelation)
	for _, edge := range edges {
		key := normalizeEndpointKey(graphNeighbor(edge, name))
		if key != "" && key != normalizeEndpointKey(name) {
			neighbors[key] = append(neighbors[key], edge)
		}
	}
	return neighbors, complete, err
}

func findGraphPath(start, target string, maxHops int, read graphEdgeReader) ([]string, []StructureGraphRelation, bool, error) {
	type step struct {
		names []string
		edges []StructureGraphRelation
	}
	targetKey := normalizeEndpointKey(target)
	startKey := normalizeEndpointKey(start)
	queue := []step{{names: []string{start}}}
	seen := map[string]bool{startKey: true}
	complete := true
	reads := 0
	for len(queue) > 0 {
		next := queue[0]
		queue = queue[1:]
		name := next.names[len(next.names)-1]
		if normalizeEndpointKey(name) == targetKey {
			return next.names, next.edges, complete, nil
		}
		if len(next.edges) >= maxHops {
			continue
		}
		if reads >= graphPathReadLimit {
			return nil, nil, false, nil
		}
		reads++
		neighbors, finished, err := graphNeighbors(name, read)
		if err != nil {
			return nil, nil, false, err
		}
		complete = complete && finished
		// A direct hit at this BFS level is at the minimum observed distance.
		if edges := neighbors[targetKey]; len(edges) > 0 {
			return append(next.names, target), append(next.edges, edges[0]), complete, nil
		}
		for _, key := range sortedKeys(neighbors) {
			if seen[key] || len(next.edges)+1 == maxHops {
				continue
			}
			if reads+len(queue) >= graphPathReadLimit {
				complete = false
				break
			}
			seen[key] = true
			edge := neighbors[key][0]
			queue = append(queue, step{
				names: append(append([]string{}, next.names...), graphNeighbor(edge, name)),
				edges: append(append([]StructureGraphRelation{}, next.edges...), edge),
			})
		}
	}
	return nil, nil, complete, nil
}
