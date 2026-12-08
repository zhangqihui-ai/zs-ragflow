package knowledge_compile

import (
	"context"
	"fmt"
	"net/url"
	"ragflow/internal/engine/types"
	kccommon "ragflow/internal/ingestion/component/knowledge_compiler/common"
	"regexp"
	"sort"
	"strings"
)

var wikiMarkdownLink = regexp.MustCompile(`\[([^\]]+)\]\(([^)]+)\)`)

// removeMergedWikiLinksToPages turns links to deleted dataset pages into plain
// text and removes the corresponding graph metadata from the surviving pages.
func (w engineWriter) removeMergedWikiLinksToPages(ctx context.Context, tenant, kb string, pages []kccommon.Product) error {
	if w.eng == nil {
		return errEngineNotConfigured
	}
	if len(pages) == 0 {
		return nil
	}
	deleted := make(map[string]struct{}, len(pages))
	for _, page := range pages {
		slug := strings.TrimSpace(kccommon.MetaString(page.Meta, "slug"))
		if slug != "" {
			slug = normalizeWikiLinkSlug(slug)
			deleted[slug] = struct{}{}
			if lastSlash := strings.LastIndexByte(slug, '/'); lastSlash >= 0 {
				deleted[slug[lastSlash+1:]] = struct{}{}
			}
		}
	}
	if len(deleted) == 0 {
		return nil
	}

	baseName := fmt.Sprintf("ragflow_%s", tenant)
	targets := make([]string, 0, len(deleted))
	for slug := range deleted {
		targets = append(targets, slug)
	}
	sort.Strings(targets)
	for _, field := range []string{"outlinks_kwd", "related_kb_pages_kwd"} {
		for {
			result, err := w.eng.Search(ctx, &types.SearchRequest{
				IndexNames: []string{baseName},
				KbIDs:      []string{kb},
				Filter: map[string]interface{}{
					"type_kwd":      compileKwdWikiPage,
					"available_int": 1,
					"kb_id":         kb,
					field:           targets,
				},
				SelectFields: []string{
					"id", "slug_kwd", "title_kwd", "entity_type_kwd", "topic_kwd", "summary_with_weight",
					"entity_names_kwd", "source_doc_ids", "source_chunk_ids", "content_with_weight",
					"outlinks_kwd", "related_kb_pages_kwd",
				},
				Limit: 1000,
			})
			if err != nil {
				return err
			}
			if result == nil || len(result.Chunks) == 0 {
				break
			}
			for _, row := range result.Chunks {
				id := kccommon.MetaString(row, "id")
				if id == "" {
					return fmt.Errorf("remove links to deleted Wiki page: matching row has no id")
				}
				update := make(map[string]interface{})
				if content := kccommon.MetaString(row, "content_with_weight"); content != "" {
					if rewritten := unlinkWikiMarkdown(content, kb, deleted); rewritten != content {
						update["content_with_weight"] = rewritten
					}
				}
				for _, linkField := range []string{"outlinks_kwd", "related_kb_pages_kwd"} {
					links := kccommon.MetaStringSlice(row, linkField)
					filtered := make([]string, 0, len(links))
					for _, link := range links {
						if _, isDeleted := deleted[normalizeWikiLinkSlug(link)]; !isDeleted {
							filtered = append(filtered, link)
						}
					}
					if len(filtered) != len(links) {
						update[linkField] = filtered
					}
				}
				if len(update) == 0 {
					return fmt.Errorf("remove links to deleted Wiki page: search matched %s but found no matching link", id)
				}
				if err := w.eng.UpdateChunks(ctx, map[string]interface{}{"id": id, "kb_id": kb}, update, baseName, kb); err != nil {
					return fmt.Errorf("remove links to deleted Wiki page from %s: %w", id, err)
				}

			}
		}
	}
	return nil
}

func unlinkWikiMarkdown(content, kb string, deleted map[string]struct{}) string {
	return wikiMarkdownLink.ReplaceAllStringFunc(content, func(match string) string {
		parts := wikiMarkdownLink.FindStringSubmatch(match)
		if len(parts) != 3 {
			return match
		}
		target := wikiArtifactTarget(parts[2], kb)
		if _, isDeleted := deleted[target]; isDeleted {
			return parts[1]
		}
		return match
	})
}

func wikiArtifactTarget(href, kb string) string {
	parsed, err := url.Parse(href)
	if err != nil {
		return ""
	}
	parts := strings.Split(strings.Trim(parsed.EscapedPath(), "/"), "/")
	if len(parts) < 4 || parts[0] != "artifact" || parts[1] != kb {
		return ""
	}
	target, err := url.PathUnescape(strings.Join(parts[2:], "/"))
	if err != nil {
		return ""
	}
	return normalizeWikiLinkSlug(target)
}

func normalizeWikiLinkSlug(slug string) string {
	slug = strings.Trim(strings.TrimSpace(slug), "/")
	slug = strings.ReplaceAll(slug, "_", "-")
	return strings.ToLower(slug)
}
