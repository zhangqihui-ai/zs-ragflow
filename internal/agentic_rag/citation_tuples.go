package agentic_rag

import (
	"regexp"
	"strings"
	"unicode/utf8"
)

var documentMarkerFieldRE = regexp.MustCompile(`^(?:\[ID:\d+\]\s*)+$`)

// rewriteDocumentTuples replaces single-line document tuples with recognized sources.
func rewriteDocumentTuples(line string, replacement func(string, string) string) string {
	if !strings.Contains(line, "doc_id:") {
		return line
	}
	var out strings.Builder
	copied := 0
	for i := 0; i < len(line); {
		offset := strings.IndexAny(line[i:], "(（")
		if offset < 0 {
			break
		}
		start := i + offset
		_, width := utf8.DecodeRuneInString(line[start:])
		i = start + width
		end, chunkID, markers := parseDocumentTuple(line[i:])
		if end == 0 {
			continue
		}
		rewritten := replacement(chunkID, markers)
		if rewritten == "" {
			continue
		}
		out.WriteString(line[copied:start])
		out.WriteString(rewritten)
		i += end
		copied = i
	}
	out.WriteString(line[copied:])
	return out.String()
}

// parseDocumentTuple scans top-level fields and returns the offset after the
// closing parenthesis, measured from the first byte inside the group.
func parseDocumentTuple(s string) (end int, chunkID, markers string) {
	var fields []string
	depth, fieldStart := 0, 0
	for i := 0; i < len(s); {
		r, size := utf8.DecodeRuneInString(s[i:])
		switch r {
		case '"', '“':
			size = scanDocumentQuote(s[i:])
			if size == 0 {
				return 0, "", ""
			}
		case '(', '（':
			depth++
		case ')', '）':
			if depth == 0 {
				fields = append(fields, s[fieldStart:i])
				chunkID, markers := parseDocumentSources(fields)
				return i + size, chunkID, markers
			}
			depth--
		case ',', '，':
			if depth == 0 {
				fields = append(fields, s[fieldStart:i])
				fieldStart = i + size
			}
		}
		i += size
	}
	return 0, "", ""
}

// scanDocumentQuote returns the byte offset after a quoted value, or zero if
// it cannot find a matching closing quote.
func scanDocumentQuote(s string) int {
	open, size := utf8.DecodeRuneInString(s)
	closeQuote := open
	switch open {
	case '"':
	case '“':
		closeQuote = '”'
	default:
		return 0
	}
	depth := 1
	for i := size; i < len(s); {
		r, width := utf8.DecodeRuneInString(s[i:])
		i += width
		switch {
		case open == '"' && r == '\\':
			_, escapedWidth := utf8.DecodeRuneInString(s[i:])
			i += escapedWidth
		case open == '“' && r == open:
			depth++
		case r == closeQuote:
			depth--
			if depth == 0 {
				return i
			}
		}
	}
	return 0
}

func parseDocumentSources(fields []string) (chunkID, citationMarkers string) {
	var hasDocID bool
	var markers strings.Builder
	for _, field := range fields {
		field = strings.TrimSpace(field)
		if field == "" {
			continue
		}
		key, value, _ := strings.Cut(field, ":")
		switch key {
		case "doc", "doc_name":
		case "doc_id":
			hasDocID = strings.TrimSpace(value) != ""
		case "chunk_id":
			match := citedChunkIDRe.FindStringSubmatch(field)
			if match == nil || match[0] != field {
				return "", ""
			}
			chunkID = match[1]
		case "snippet":
			snippet := strings.TrimSpace(value)
			if end := scanDocumentQuote(snippet); end == 0 || end != len(snippet) {
				return "", ""
			}
		default:
			if !documentMarkerFieldRE.MatchString(field) {
				return "", ""
			}
			markers.WriteString(field)
		}
	}
	if !hasDocID {
		return "", ""
	}
	return chunkID, markers.String()
}
