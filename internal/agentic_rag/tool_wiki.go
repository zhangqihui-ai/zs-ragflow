package agentic_rag

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/cloudwego/eino/components/tool"
	"github.com/cloudwego/eino/schema"
	"go.uber.org/zap"

	"ragflow/internal/agent/runtime"
	"ragflow/internal/common"
	"ragflow/internal/engine"
	wikicompiler "ragflow/internal/ingestion/component/knowledge_compiler/wiki"
	"ragflow/internal/service/wikisearch"
)

const (
	searchWikiToolName    = "search_wiki"
	readWikiPageToolName  = "read_wiki_page"
	wikiSearchDescription = "Find compiled Wiki entries by title, slug, name or summary. Search with short topic or entity names and aliases. Results are leads, not citations."
	wikiReadDescription   = "Read a Wiki entry or heading and check the accompanying original document excerpts. Cite only original excerpts with a ref that supports the claim. Use regular chunk retrieval if the Wiki evidence is missing or insufficient."
)

const wikiFallbackNotice = "No usable Wiki evidence was found for this request. Search the original document chunks."

type wikiSearchArgs struct {
	Query     string   `json:"query"`
	Keywords  []string `json:"keywords"`
	DatasetID string   `json:"dataset_id"`
}

type wikiReadArgs struct {
	DatasetID string `json:"dataset_id"`
	PageID    string `json:"page_id"`
	Section   string `json:"section"`
	Offset    int    `json:"offset"`
	Query     string `json:"query"`
	LinksOnly bool   `json:"links_only"`
}

type wikiTool struct {
	name       string
	datasetIDs []string
	engine     engine.DocEngine
}

func (t *wikiTool) Info(_ context.Context) (*schema.ToolInfo, error) {
	params := map[string]*schema.ParameterInfo{
		"dataset_id": {Type: schema.String, Desc: "Restrict to a bound knowledge base."},
	}
	description := wikiSearchDescription
	if t.name == searchWikiToolName {
		params["query"] = &schema.ParameterInfo{Type: schema.String, Required: true, Desc: "Short title, topic or entity name."}
		params["keywords"] = &schema.ParameterInfo{Type: schema.Array, Desc: "Optional aliases or alternate search terms.", ElemInfo: &schema.ParameterInfo{Type: schema.String}}
	} else {
		description = wikiReadDescription
		params["dataset_id"].Required = true
		params["page_id"] = &schema.ParameterInfo{Type: schema.String, Required: true, Desc: "Page ID from search_wiki."}
		params["section"] = &schema.ParameterInfo{Type: schema.String, Desc: "Exact heading from the page outline."}
		params["offset"] = &schema.ParameterInfo{Type: schema.Integer, Desc: "Character offset for page text, or entry offset with links_only. Use next_offset to continue."}
		params["query"] = &schema.ParameterInfo{Type: schema.String, Desc: "A short term to help rank original source excerpts."}
		params["links_only"] = &schema.ParameterInfo{Type: schema.Boolean, Desc: "Read incoming and outgoing Wiki links in scope, with full counts of distinct linked entries and directed links. Includes original excerpts for the originating entry."}
	}
	return &schema.ToolInfo{Name: t.name, Desc: description, ParamsOneOf: schema.NewParamsOneOfByParams(params)}, nil
}

func (t *wikiTool) InvokableRun(ctx context.Context, args string, _ ...tool.Option) (string, error) {
	if t.name == searchWikiToolName {
		return guardedToolRun(ctx, t.name, t.search, args)
	}
	return guardedToolRun(ctx, t.name, t.read, args)
}

func wikiScopes(ctx context.Context, datasetIDs []string) []wikisearch.PageScope {
	docs, _ := resolveDocumentScope(ctx, nil)
	tenants := DatasetTenants(ctx, datasetIDs)
	scopes := make([]wikisearch.PageScope, 0, len(tenants))
	for _, id := range datasetIDs {
		if tenant := tenants[id]; tenant != "" {
			scopes = append(scopes, wikisearch.PageScope{TenantID: tenant, DatasetID: id, DocumentIDs: docs})
		}
	}
	return scopes
}

func (t *wikiTool) search(ctx context.Context, input string) (string, error) {
	var args wikiSearchArgs
	if err := json.Unmarshal([]byte(input), &args); err != nil {
		return "", err
	}
	terms := common.DeduplicateTrimmed(append([]string{args.Query}, args.Keywords...))
	if len(terms) == 0 {
		return "", fmt.Errorf("a topic or keyword is required")
	}
	terms = terms[:min(len(terms), 6)]
	for _, term := range terms {
		if len([]rune(term)) > 128 {
			return "", fmt.Errorf("use shorter Wiki search terms (at most 128 characters each)")
		}
	}
	datasets := t.datasetIDs
	if args.DatasetID != "" {
		var err error
		datasets, err = resolveDatasetScope(datasets, []string{args.DatasetID})
		if err != nil {
			return "", err
		}
	}
	var hits []wikisearch.PageHit
	for _, scope := range wikiScopes(ctx, datasets) {
		found, err := scope.SearchPages(ctx, t.engine, terms)
		if err != nil {
			common.DebugCtx(ctx, "agentic_rag: Wiki search failed", zap.Error(err))
			continue
		}
		hits = append(hits, found...)
	}
	slices.SortStableFunc(hits, func(a, b wikisearch.PageHit) int { return b.Score - a.Score })
	if len(hits) == 0 {
		return wikiFallbackNotice, nil
	}
	hits = hits[:min(len(hits), 5)]
	for i := range hits {
		hits[i].Summary = truncateRunes(hits[i].Summary, 320)
		hits[i].Title = truncateRunes(hits[i].Title, 160)
	}
	data, err := json.Marshal(hits)
	return string(data), err
}

func (t *wikiTool) read(ctx context.Context, input string) (string, error) {
	var args wikiReadArgs
	if err := json.Unmarshal([]byte(input), &args); err != nil {
		return "", err
	}
	if args.DatasetID == "" || args.PageID == "" || args.Offset < 0 {
		return "", fmt.Errorf("dataset_id and page_id are required and offset must be nonnegative")
	}
	datasets, err := resolveDatasetScope(t.datasetIDs, []string{args.DatasetID})
	if err != nil {
		return "", err
	}
	scopes := wikiScopes(ctx, datasets)
	if len(scopes) == 0 {
		return wikiFallbackNotice, nil
	}
	scope := scopes[0]
	page, err := scope.ReadPage(ctx, t.engine, args.PageID, !args.LinksOnly)
	if err != nil || page == nil {
		return wikiFallbackNotice, nil
	}
	wikiRef := WikiReference{DatasetID: args.DatasetID, PageID: page.ID, PageType: page.Category, Slug: page.Slug, Title: page.Title, DocumentID: page.DocumentID}
	if args.LinksOnly {
		var result strings.Builder
		writeWikiLinks(ctx, &result, scope, t.engine, page, args.Offset)
		sources, err := scope.ReadSources(ctx, t.engine, page)
		if err != nil {
			common.DebugCtx(ctx, "agentic_rag: Wiki link source lookup failed", zap.Error(err))
		}
		result.WriteString("<notice>Wiki links are recorded associations. The excerpts below are provenance for the originating entry. They support individual relationships only when the text explicitly says so.</notice>\n")
		term := strings.TrimSpace(args.Query)
		if term == "" {
			term = page.Title
		}
		writeWikiSources(ctx, &result, wikiRef, sources, term)
		return result.String(), nil
	}
	if strings.TrimSpace(page.Markdown) == "" {
		return wikiFallbackNotice, nil
	}
	if args.Section != "" {
		section, err := scope.ReadSection(ctx, t.engine, page, args.Section)
		if err != nil {
			common.DebugCtx(ctx, "agentic_rag: Wiki section lookup failed", zap.Error(err))
		}
		if section != nil {
			page = section
		} else {
			sections := wikicompiler.ParseOutline(page.Markdown)
			index := slices.IndexFunc(sections, func(section wikicompiler.Section) bool {
				return strings.EqualFold(section.Title, strings.TrimSpace(args.Section))
			})
			if index < 0 {
				return "Wiki heading not found. Read the page without a section to see its headings.", nil
			}
			page.Markdown = sections[index].Content
		}
	}
	body := []rune(page.Markdown)
	if args.Offset >= len(body) {
		return "No Wiki text at this offset.", nil
	}
	sources, err := scope.ReadSources(ctx, t.engine, page)
	if err != nil || len(sources) == 0 {
		return wikiFallbackNotice, nil
	}
	term := strings.TrimSpace(args.Query)
	if term == "" {
		term = strings.TrimSpace(args.Section)
	}
	limit := min(args.Offset+2400, len(body))
	var result strings.Builder
	fmt.Fprintf(&result, "<wiki_page title=\"%s\" offset=\"%d\"", xmlEscape(truncateRunes(page.Title, 160)), args.Offset)
	if limit < len(body) {
		fmt.Fprintf(&result, " next_offset=\"%d\"", limit)
	}
	fmt.Fprintf(&result, "><compiled_text>%s</compiled_text>\n", xmlEscape(string(body[args.Offset:limit])))
	if args.Section == "" && args.Offset == 0 {
		writeWikiLinks(ctx, &result, scope, t.engine, page, 0)
		for i, section := range wikicompiler.ParseOutline(page.Markdown) {
			if i >= 40 {
				break
			}
			if section.Title != "" {
				fmt.Fprintf(&result, "<heading>%s</heading>\n", xmlEscape(truncateRunes(section.Title, 160)))
			}
		}
	}
	result.WriteString("<notice>Wiki prose is a lead. Cite only original excerpts that directly support the answer; use ordinary chunk retrieval if they do not.</notice>\n")
	writeWikiSources(ctx, &result, wikiRef, sources, term)
	result.WriteString("</wiki_page>")
	return result.String(), nil
}

func writeWikiSources(ctx context.Context, result *strings.Builder, wikiRef WikiReference, sources []wikisearch.Source, term string) {
	if term != "" {
		term = strings.ToLower(truncateRunes(term, 128))
		slices.SortStableFunc(sources, func(a, b wikisearch.Source) int {
			return strings.Count(strings.ToLower(b.Text), term) - strings.Count(strings.ToLower(a.Text), term)
		})
	}
	for _, source := range sources[:min(len(sources), 4)] {
		excerpt := wikiSourceExcerpt(source.Text, term)
		chunk := runtime.RetrievalChunk{ID: source.ID, DocumentID: source.DocumentID, DocumentName: source.DocumentName, DatasetID: wikiRef.DatasetID, Content: excerpt}
		result.WriteString(renderChunksXML(ctx, source.DocumentID, []runtime.RetrievalChunk{chunk}, "", ""))
		evidenceRegistryFrom(ctx).recordWikiPage(source.ID, wikiRef)
	}
}

func writeWikiLinks(ctx context.Context, result *strings.Builder, scope wikisearch.PageScope, de engine.DocEngine, page *wikisearch.Page, offset int) {
	links, err := scope.ReadLinks(ctx, de, page)
	if err != nil {
		common.DebugCtx(ctx, "agentic_rag: Wiki link lookup failed", zap.Error(err))
		result.WriteString("<wiki_links status=\"unavailable\"/>\n")
		return
	}
	outgoing, incoming := 0, 0
	titles := make([]string, len(links))
	titleCounts := make(map[string]int, len(links))
	for i, link := range links {
		titles[i] = truncateRunes(link.Title, 160)
		titleCounts[titles[i]]++
		if link.Outgoing {
			outgoing++
		}
		if link.Incoming {
			incoming++
		}
	}
	offset = min(offset, len(links))
	end := min(offset+64, len(links))
	fmt.Fprintf(result, "<wiki_links count=\"%d\" directed_count=\"%d\" outgoing_count=\"%d\" incoming_count=\"%d\" dataset_id=\"%s\" offset=\"%d\"",
		len(links), outgoing+incoming, outgoing, incoming, xmlEscape(scope.DatasetID), offset)
	if end < len(links) {
		fmt.Fprintf(result, " next_offset=\"%d\"", end)
	}
	result.WriteString(">\n")
	for i := offset; i < end; i++ {
		link, label := links[i], titles[i]
		if titleCounts[label] > 1 {
			label += " (" + link.Slug + ")"
		}
		fmt.Fprintf(result, "<link index=\"%d\" page_id=\"%s\" slug=\"%s\" outgoing=\"%t\" incoming=\"%t\">%s</link>\n",
			i+1, xmlEscape(link.PageID), xmlEscape(link.Slug), link.Outgoing, link.Incoming, xmlEscape(label))
	}
	result.WriteString("</wiki_links>\n")
}

func wikiSourceExcerpt(text, term string) string {
	if term != "" {
		lower := strings.ToLower(text)
		if index := strings.Index(lower, term); index >= 0 {
			start := len([]rune(lower[:index]))
			return truncateRunes(string([]rune(text)[max(0, start-200):]), 1000)
		}
	}
	return truncateRunes(text, 1000)
}
