package entity

import (
	"encoding/json"
	"strings"
)

// DatabaseCatalog keeps source metadata separate from connection credentials.
type DatabaseCatalog struct {
	Version   int64             `json:"version"`
	Tables    []CatalogTable    `json:"tables"`
	Relations []CatalogRelation `json:"relations"`
}
type CatalogTable struct {
	Name    string         `json:"name"`
	Comment string         `json:"comment"`
	Label   string         `json:"label"`
	Note    string         `json:"note"`
	Rows    *int64         `json:"rows"`
	Missing bool           `json:"missing,omitempty"`
	Fields  []CatalogField `json:"fields"`
}
type CatalogField struct {
	Name     string `json:"name"`
	Type     string `json:"type"`
	Comment  string `json:"comment"`
	PK       bool   `json:"pk"`
	Nullable bool   `json:"nullable"`
	Label    string `json:"label"`
	Note     string `json:"note"`
	Enabled  bool   `json:"enabled"`
	Preview  string `json:"preview"`
	Missing  bool   `json:"missing,omitempty"`
}
type CatalogRelation struct {
	From     string `json:"from"`
	Field    string `json:"field"`
	To       string `json:"to"`
	Ref      string `json:"ref"`
	Kind     string `json:"kind"`
	Note     string `json:"note"`
	Physical bool   `json:"physical"`
}

func (c Connector) DatabaseCatalog() (DatabaseCatalog, error) {
	var schema DatabaseCatalog
	if c.CatalogJSON != nil && *c.CatalogJSON != "" {
		if err := json.Unmarshal([]byte(*c.CatalogJSON), &schema); err != nil {
			return schema, err
		}
	}
	schema.Version = c.CatalogVersion
	return schema, nil
}
func (c Connector) IsSQLSource() bool { return c.Source == "mysql" || c.Source == "postgresql" }
func (c Connector) DatabasePaused() bool {
	if !c.IsSQLSource() {
		return false
	}
	if q, _ := c.Config["query"].(string); strings.TrimSpace(q) != "" {
		return false
	}
	cat, err := c.DatabaseCatalog()
	if err != nil {
		return true
	}
	scope, selected := DatabaseSelection(c.Config)
	if c.CatalogJSON == nil {
		return scope == "selected" && len(selected) == 0
	}
	for _, t := range cat.Tables {
		if !t.Missing && IncludesTable(scope, selected, t.Name) {
			return false
		}
	}
	return true
}
func DatabaseSelection(config map[string]any) (string, map[string]bool) {
	scope, _ := config["table_scope"].(string)
	selected := map[string]bool{}
	switch raw := config["tables"].(type) {
	case []string:
		for _, v := range raw {
			selected[v] = true
		}
	case []any:
		for _, v := range raw {
			if name, ok := v.(string); ok {
				selected[name] = true
			}
		}
	case string:
		for _, name := range strings.Split(raw, ",") {
			if v := strings.TrimSpace(name); v != "" {
				selected[v] = true
			}
		}
	}
	if scope == "" {
		scope = "all"
		if len(selected) > 0 {
			scope = "selected"
		}
	}
	return scope, selected
}
func IncludesTable(scope string, selected map[string]bool, name string) bool {
	return scope == "all" || scope == "selected" && selected[name] || scope == "except" && !selected[name]
}
