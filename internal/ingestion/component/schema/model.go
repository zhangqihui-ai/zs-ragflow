package schema

// DefaultModel keeps a node bound to model management across saves and publishes.
// An empty field can instead inherit a fixed dataset or template model.
const DefaultModel = "__default__"

// ModelRef maps the explicit default to the runtime resolver's empty reference.
// Call only after applying configuration overrides.
func ModelRef(ref string) string {
	if ref == DefaultModel {
		return ""
	}
	return ref
}
