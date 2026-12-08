package task

import "strings"

// collectManagedMetadataKeys gathers the deduplicated managed metadata keys
// declared by pipeline components (such as Extractor in Resume mode) before
// ProcessChunksForPipeline strips the internal bookkeeping key.
func collectManagedMetadataKeys(chunks []map[string]any) []string {
	var out []string
	seen := make(map[string]struct{})
	add := func(k string) {
		k = strings.TrimSpace(k)
		if k == "" {
			return
		}
		if _, ok := seen[k]; ok {
			return
		}
		seen[k] = struct{}{}
		out = append(out, k)
	}
	for _, ck := range chunks {
		raw, ok := ck["_managed_metadata_keys"]
		if !ok || raw == nil {
			continue
		}
		switch list := raw.(type) {
		case []string:
			for _, k := range list {
				add(k)
			}
		case []any:
			for _, item := range list {
				if k, ok := item.(string); ok {
					add(k)
				}
			}
		}
	}
	return out
}
