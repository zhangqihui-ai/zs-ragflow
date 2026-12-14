package wikisearch

import (
	"context"
	"slices"
	"strings"

	"ragflow/internal/engine"
	"ragflow/internal/engine/types"
)

// PageScope is the authorized dataset and optional document set for a Wiki read.
// A nil DocumentIDs slice covers the dataset, while an empty slice covers nothing.
type PageScope struct {
	TenantID    string
	DatasetID   string
	DocumentIDs []string
}

var pageFields = []string{
	"id", "kb_id", "doc_id", "scope_kwd", "available_int", "slug_kwd",
	"title_kwd", "summary_with_weight", "entity_names_kwd", "source_doc_ids",
}

// LoadPageBody reads the markdown from a Wiki projection or its stored row.
func LoadPageBody(ctx context.Context, de engine.DocEngine, tenantID, datasetID string, row map[string]any) (string, error) {
	if body := types.WikiPageContent(row); body != "" {
		return body, nil
	}
	raw, err := de.GetChunk(ctx, tenantIndexName(tenantID), firstString(row["id"]), []string{datasetID})
	if err != nil {
		return "", err
	}
	stored, _ := raw.(map[string]any)
	return types.WikiPageContent(stored), nil
}

// PageSlug returns the bare slug used by the artifact page API.
func PageSlug(row map[string]any) string {
	slug := firstString(row["slug_kwd"])
	if category := types.WikiPageCategory(row); category != "" {
		return strings.TrimPrefix(slug, category+"/")
	}
	return slug
}

func (s PageScope) filter(role string) map[string]any {
	filter := map[string]any{"type_kwd": role}
	if s.DocumentIDs == nil {
		filter["available_int"] = 1
	} else {
		filter["doc_id"] = s.DocumentIDs
		filter["must_not"] = map[string]any{"scope_kwd": "dataset"}
	}
	return filter
}

func (s PageScope) allows(row map[string]any) bool {
	if firstString(row["kb_id"]) != s.DatasetID {
		return false
	}
	if s.DocumentIDs == nil {
		return true
	}
	// A merged body can still describe a document removed from source_doc_ids
	// during cleanup. For a narrowed turn only use direct document contributions.
	docID := firstString(row["doc_id"])
	if docID == s.DatasetID || firstString(row["scope_kwd"]) == "dataset" || !slices.Contains(s.DocumentIDs, docID) {
		return false
	}
	for _, source := range stringArray(row["source_doc_ids"]) {
		if source != docID {
			return false
		}
	}
	return true
}

func (s PageScope) search(ctx context.Context, de engine.DocEngine, req types.SearchRequest) ([]map[string]any, error) {
	if de == nil || s.TenantID == "" || s.DatasetID == "" || (s.DocumentIDs != nil && len(s.DocumentIDs) == 0) {
		return nil, nil
	}
	req.IndexNames = []string{tenantIndexName(s.TenantID)}
	req.KbIDs = []string{s.DatasetID}
	req.IncludeUnavailable = true
	result, err := de.Search(ctx, &req)
	if err != nil || result == nil {
		return nil, err
	}
	return result.Chunks, nil
}

// HasPages checks whether searchable page rows exist in this scope.
func (s PageScope) HasPages(ctx context.Context, de engine.DocEngine) bool {
	limit := 1
	if s.DocumentIDs != nil {
		limit = 16
	}
	rows, err := s.search(ctx, de, types.SearchRequest{
		Filter: s.filter(compileKWDWikiPage), SelectFields: pageFields, Limit: limit,
	})
	return err == nil && slices.ContainsFunc(rows, s.allows)
}

// PageHit is a metadata-only result keyed by the stored row ID.
type PageHit struct {
	DatasetID string `json:"dataset_id"`
	PageID    string `json:"page_id"`
	Title     string `json:"title"`
	Slug      string `json:"slug"`
	Summary   string `json:"summary,omitempty"`
	Score     int    `json:"-"`
}

// SearchPages ranks exact metadata matches first and bounds the fallback scan.
func (s PageScope) SearchPages(ctx context.Context, de engine.DocEngine, terms []string) ([]PageHit, error) {
	fields := append(slices.Clone(pageFields), "compile_kwd", "entity_type_kwd", "page_type_kwd")
	req := types.SearchRequest{
		Filter: s.filter(compileKWDWikiPage), SelectFields: fields, Limit: 32,
	}
	clauses := []map[string]any{{"title_kwd": terms}, {"slug_kwd": terms}, {"entity_names_kwd": terms}}
	req.Filter["or"] = clauses
	exact, exactErr := s.search(ctx, de, req)

	delete(req.Filter, "or")
	req.MatchExprs = []any{&types.MatchTextExpr{
		Fields: []string{"title_tks^5", "content_ltks"}, MatchingText: strings.Join(terms, " "), TopN: req.Limit,
	}}
	lexical, lexicalErr := s.search(ctx, de, req)

	req.MatchExprs = nil
	req.Limit = 128
	req.OrderBy = (&types.OrderByExpr{}).Desc("outlinks_int").Asc("title_kwd")
	metadata, metadataErr := s.search(ctx, de, req)
	if exactErr != nil && lexicalErr != nil && metadataErr != nil {
		return nil, metadataErr
	}

	var hits []PageHit
	seen := make(map[string]bool)
	for _, row := range slices.Concat(exact, lexical, metadata) {
		id := firstString(row["id"])
		if id == "" || seen[id] || !s.allows(row) {
			continue
		}
		title, slug, summary := firstString(row["title_kwd"]), PageSlug(row), firstString(row["summary_with_weight"])
		score := scorePage(terms, title, slug, firstString(row["slug_kwd"]), summary, stringArray(row["entity_names_kwd"]))
		if score == 0 {
			continue
		}
		seen[id] = true
		hits = append(hits, PageHit{DatasetID: s.DatasetID, PageID: id, Title: title, Slug: slug, Summary: summary, Score: score})
	}
	return hits, nil
}

func scorePage(terms []string, title, slug, storedSlug, summary string, names []string) int {
	title, slug, storedSlug, summary = strings.ToLower(title), strings.ToLower(slug), strings.ToLower(storedSlug), strings.ToLower(summary)
	score := 0
	for _, keyword := range terms {
		term := strings.ToLower(keyword)
		switch {
		case title == term || slug == term || storedSlug == term:
			score += 20
		case strings.Contains(title, term) || strings.Contains(slug, term):
			score += 8
		case slices.ContainsFunc(names, func(name string) bool { return strings.EqualFold(name, keyword) }):
			score += 5
		case strings.Contains(summary, term):
			score += 2
		}
	}
	return score
}

// Page is the stored markdown and its source anchors.
type Page struct {
	ID             string
	Title          string
	Slug           string
	FullSlug       string
	Category       string
	DocumentID     string
	Markdown       string
	SourceChunkIDs []string
	SourceDocIDs   []string
	Outlinks       []string
}

// ReadPage checks scope again even when the ID came from SearchPages.
func (s PageScope) ReadPage(ctx context.Context, de engine.DocEngine, id string, includeBody bool) (*Page, error) {
	filter := s.filter(compileKWDWikiPage)
	filter["id"] = []string{id}
	fields := append(slices.Clone(pageFields), "outlinks_kwd", "source_chunk_ids",
		"compile_kwd", "entity_type_kwd", "page_type_kwd")
	if includeBody {
		fields = append(fields, "content_with_weight")
	}
	rows, err := s.search(ctx, de, types.SearchRequest{
		Filter: filter, Limit: 1,
		SelectFields: fields,
	})
	if err != nil || len(rows) == 0 || !s.allows(rows[0]) {
		return nil, err
	}
	row := rows[0]
	var body string
	if includeBody {
		body, err = LoadPageBody(ctx, de, s.TenantID, s.DatasetID, row)
		if err != nil {
			return nil, err
		}
	}
	docs := stringArray(row["source_doc_ids"])
	var documentID string
	if s.DocumentIDs != nil {
		documentID = firstString(row["doc_id"])
		docs = []string{documentID}
	}
	return &Page{
		ID:    id,
		Title: firstString(row["title_kwd"]), Markdown: body,
		Slug: PageSlug(row), FullSlug: firstString(row["slug_kwd"]), Category: types.WikiPageCategory(row), DocumentID: documentID,
		SourceChunkIDs: stringArray(row["source_chunk_ids"]), SourceDocIDs: docs,
		Outlinks: stringArray(row["outlinks_kwd"]),
	}, nil
}

// PageLink is a distinct neighboring Wiki page with its link directions.
type PageLink struct {
	PageID, Title, Slug string
	Outgoing, Incoming  bool
}

// ReadLinks resolves direct Wiki links in both directions within the same scope.
func (s PageScope) ReadLinks(ctx context.Context, de engine.DocEngine, page *Page) ([]PageLink, error) {
	if page.FullSlug == "" {
		return nil, nil
	}
	directions := make(map[string]PageLink)
	if s.DocumentIDs == nil {
		edges, err := ReadGraphEdges(ctx, de, s.TenantID, s.DatasetID, page.FullSlug)
		if err != nil {
			return nil, err
		}
		for _, edge := range edges {
			slug := edge.From
			if slug == page.FullSlug {
				slug = edge.To
			}
			link := directions[slug]
			link.Outgoing = link.Outgoing || edge.From == page.FullSlug
			link.Incoming = link.Incoming || edge.To == page.FullSlug
			directions[slug] = link
		}
	} else {
		// The graph index contains dataset aggregates. For a document-limited
		// read, derive directions only from the allowed document contributions.
		for _, slug := range page.Outlinks {
			if slug != "" && slug != page.FullSlug {
				directions[slug] = PageLink{Outgoing: true}
			}
		}
		filter := s.filter(compileKWDWikiPage)
		filter["outlinks_kwd"] = []string{page.FullSlug}
		err := s.scan(ctx, de, types.SearchRequest{
			Filter: filter, SelectFields: append(slices.Clone(pageFields), "outlinks_kwd"),
		}, func(row map[string]any) {
			slug := firstString(row["slug_kwd"])
			if slug != "" && slug != page.FullSlug && s.allows(row) &&
				slices.Contains(stringArray(row["outlinks_kwd"]), page.FullSlug) {
				link := directions[slug]
				link.Incoming = true
				directions[slug] = link
			}
		})
		if err != nil {
			return nil, err
		}
	}
	slugs := make([]string, 0, len(directions))
	for slug := range directions {
		slugs = append(slugs, slug)
	}
	slices.Sort(slugs)
	for start := 0; start < len(slugs); start += 256 {
		batch := slugs[start:min(start+256, len(slugs))]
		filter := s.filter(compileKWDWikiPage)
		filter["slug_kwd"] = batch
		err := s.scan(ctx, de, types.SearchRequest{Filter: filter, SelectFields: pageFields}, func(row map[string]any) {
			id, slug, title := firstString(row["id"]), firstString(row["slug_kwd"]), firstString(row["title_kwd"])
			link, expected := directions[slug]
			if expected && link.PageID == "" && id != "" && id != page.ID && title != "" && s.allows(row) {
				link.PageID, link.Slug, link.Title = id, slug, title
				directions[slug] = link
			}
		})
		if err != nil {
			return nil, err
		}
	}
	links := make([]PageLink, 0, len(slugs))
	for _, slug := range slugs {
		if link := directions[slug]; link.PageID != "" {
			links = append(links, link)
		}
	}
	return links, nil
}

// ReadSection looks up a stored child of an already scoped Wiki page.
func (s PageScope) ReadSection(ctx context.Context, de engine.DocEngine, page *Page, title string) (*Page, error) {
	filter := s.filter("wiki_section")
	filter["parent_kwd"] = page.ID
	filter["title_kwd"] = title
	rows, err := s.search(ctx, de, types.SearchRequest{
		Filter: filter, Limit: 1,
		SelectFields: append(slices.Clone(pageFields), "content_with_weight", "source_chunk_ids"),
	})
	if err != nil || len(rows) == 0 || !s.allows(rows[0]) {
		return nil, err
	}
	row := rows[0]
	body, err := LoadPageBody(ctx, de, s.TenantID, s.DatasetID, row)
	if err != nil || body == "" {
		return nil, err
	}
	chunks := stringArray(row["source_chunk_ids"])
	if len(chunks) == 0 {
		chunks = page.SourceChunkIDs
	}
	return &Page{Title: page.Title, Markdown: body, SourceChunkIDs: chunks, SourceDocIDs: page.SourceDocIDs}, nil
}

// Source is an original chunk referenced by the Wiki page.
type Source struct {
	ID, DocumentID, DocumentName, Text string
}

// ReadSources loads original, enabled chunks in a single request.
func (s PageScope) ReadSources(ctx context.Context, de engine.DocEngine, page *Page) ([]Source, error) {
	ids := make([]string, 0, 24)
	for _, id := range page.SourceChunkIDs {
		if id != "" && !slices.Contains(ids, id) {
			ids = append(ids, id)
			if len(ids) == cap(ids) {
				break
			}
		}
	}
	if len(ids) == 0 {
		return nil, nil
	}
	filter := map[string]any{"id": ids, "available_int": 1, "must_not": map[string]any{"exists": "compile_kwd"}}
	docs := page.SourceDocIDs
	if len(docs) == 0 {
		docs = s.DocumentIDs
	}
	if len(docs) > 0 {
		filter["doc_id"] = docs
	}
	rows, err := s.search(ctx, de, types.SearchRequest{
		Filter: filter, Limit: len(ids),
		SelectFields: []string{"id", "kb_id", "doc_id", "docnm_kwd", "content_with_weight"},
	})
	var sources []Source
	for _, row := range rows {
		id := firstString(row["id"])
		docID := firstString(row["doc_id"])
		text := firstString(row["content_with_weight"])
		if firstString(row["kb_id"]) != s.DatasetID || docID == "" ||
			(len(docs) > 0 && !slices.Contains(docs, docID)) ||
			(s.DocumentIDs != nil && !slices.Contains(s.DocumentIDs, docID)) ||
			!slices.Contains(ids, id) || strings.TrimSpace(text) == "" {
			continue
		}
		sources = append(sources, Source{ID: id, DocumentID: docID, DocumentName: firstString(row["docnm_kwd"]), Text: text})
	}
	return sources, err
}
