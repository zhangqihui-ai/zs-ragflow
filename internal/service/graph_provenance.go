package service

import (
	"ragflow/internal/common"
	"strings"
)

func graphSourceDocIDs(payload, row map[string]interface{}) []string {
	var values []string
	add := func(value interface{}) {
		switch v := value.(type) {
		case []string:
			values = append(values, v...)
		case []interface{}:
			for _, item := range v {
				if id, ok := item.(string); ok {
					values = append(values, id)
				}
			}
		case string:
			values = append(values, v)
		}
	}
	if payload != nil {
		add(payload["source_doc_ids"])
	}
	if len(values) == 0 && row != nil {
		add(row["source_doc_ids"])
	}
	// Doc-level structure rows identify their source with doc_id, not
	// source_doc_ids (which is a merged, multi-document provenance column).
	// Fall back to doc_id only for scope="doc" rows so dataset-level rows keep
	// their explicit provenance and are not mis-attributed to the dataset id.
	if len(values) == 0 && row != nil && strings.EqualFold(firstStringValue(row["scope_kwd"]), "doc") {
		add(row["doc_id"])
	}
	return common.Deduplicate(values)
}
