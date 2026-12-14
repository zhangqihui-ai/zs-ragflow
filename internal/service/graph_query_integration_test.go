//go:build integration

package service

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"

	"ragflow/internal/agent/runtime"
	"ragflow/internal/agentic_rag"
	"ragflow/internal/common"
	"ragflow/internal/engine"
	"ragflow/internal/server"
	"ragflow/internal/service/wikisearch"
)

func TestGraphQueryModes_Integration(t *testing.T) {
	config := os.Getenv("RAGFLOW_TEST_CONFIG")
	if config == "" {
		t.Skip("requires RAGFLOW_TEST_CONFIG with a development Elasticsearch service")
	}
	if err := common.InitLogger("info", common.FileOutput{}, ""); err != nil {
		t.Fatal(err)
	}
	if err := server.Init(config); err != nil {
		t.Fatal(err)
	}
	if err := engine.InitDocEngine(t.Context()); err != nil {
		t.Fatal(err)
	}
	setupCompilationGroupTestDB(t)
	de := engine.Get()
	tenantID, datasetID := common.GenerateUUID(), common.GenerateUUID()
	index := wikiIndexName(tenantID)
	ctx := agentic_rag.WithDatasetTenants(t.Context(), map[string]string{datasetID: tenantID})
	ctx = agentic_rag.WithEvidenceRegistry(ctx, agentic_rag.NewEvidenceRegistry())
	if err := de.CreateChunkStore(ctx, index, datasetID, 1024, "naive", ""); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := de.DropChunkStore(context.Background(), index, datasetID); err != nil {
			t.Error(err)
		}
	})
	originalGraph := agentic_rag.GetKgService()
	agentic_rag.SetKgService(NewGraphQueryService(de))
	t.Cleanup(func() { agentic_rag.SetKgService(originalGraph) })
	originalGrep := runtime.GetGrepService()
	runtime.SetGrepService(agentic_rag.NewGrepAdapter(de))
	t.Cleanup(func() { runtime.SetGrepService(originalGrep) })

	var rows []map[string]interface{}
	addRow := func(id, kind, docID, template string, payload map[string]interface{}) map[string]interface{} {
		body, err := json.Marshal(payload)
		if err != nil {
			t.Fatal(err)
		}
		scope, available := "dataset", 1
		if docID != datasetID {
			scope, available = "doc", 0
		}
		row := map[string]interface{}{
			"id": id, "doc_id": docID, "kb_id": datasetID, "scope_kwd": scope,
			"available_int": available, "compile_kwd": "graph", "type_kwd": kind,
			"content_with_weight": string(body), "compilation_template_ids": []string{template},
			"source_chunk_ids": []string{"source-" + id}, "source_doc_ids": []string{"deployment"},
		}
		rows = append(rows, row)
		return row
	}
	addEntity := func(id, name, docID, template string, aliases ...string) {
		row := addRow(id, "entity", docID, template, map[string]interface{}{"name": name, "type": "service", "aliases": aliases})
		row["name_kwd"] = strings.ToLower(name)
	}
	addEdge := func(id, from, to, kind, docID, template string) {
		row := addRow(id, "relation", docID, template, map[string]interface{}{"from": from, "to": to, "type": kind})
		row["from_entity_kwd"], row["to_entity_kwd"] = strings.ToLower(from), strings.ToLower(to)
	}
	const production = "production"
	const secondary = "secondary"
	addEntity("gateway", "API 网关", datasetID, production, "入口网关", "服务")
	for i, name := range []string{"身份认证", "审计平台", "模型服务"} {
		addEntity(fmt.Sprintf("service-%d", i), name, datasetID, production, "服务")
	}
	addEntity("secondary-a", "API 网关", datasetID, secondary)
	addEntity("secondary-b", "独立监控", datasetID, secondary)
	addEntity("allowed-a", "API 网关", "deployment", production)
	addEntity("allowed-b", "身份认证", "deployment", production)
	addEntity("restricted-a", "API 网关", "other-doc", production)
	addEntity("restricted-b", "限制组件", "other-doc", production)

	addEdge("a-auth", "API 网关", "身份认证", "depends_on", datasetID, production)
	addEdge("a-audit", "API 网关", "审计平台", "depends_on", datasetID, production)
	addEdge("duplicate", "API 网关", "身份认证", "depends_on", datasetID, production)
	addEdge("additional-relation", "API 网关", "身份认证", "dispatches_to", datasetID, production)
	addEdge("self-loop", "API 网关", "API 网关", "depends_on", datasetID, production)
	addEdge("auth-model", "身份认证", "模型服务", "authorizes", datasetID, production)
	addEdge("model-audit", "模型服务", "审计平台", "depends_on", datasetID, production)
	addEdge("secondary-edge", "API 网关", "独立监控", "depends_on", datasetID, secondary)
	addEdge("allowed-edge", "API 网关", "身份认证", "depends_on", "deployment", production)
	addEdge("restricted-edge", "API 网关", "限制组件", "depends_on", "other-doc", production)
	addEntity("busy", "高频服务", datasetID, production)
	for i := range 520 {
		addEdge(fmt.Sprintf("busy-%03d", i), "高频服务", "审计平台", "reports_to", datasetID, production)
	}
	// Sorts after the first relation page and resolves to a distinct entity.
	addEdge("busy-z", "高频服务", "身份认证", "reports_to", datasetID, production)
	rows = append(rows, map[string]interface{}{
		"id": "source-a-auth", "doc_id": "deployment", "kb_id": datasetID, "available_int": 1,
		"docnm_kwd": "上线方案.txt", "content_with_weight": "API 网关依赖身份认证。上线窗口为 02:00。",
	})
	rows = append(rows, map[string]interface{}{
		"id": "checklist-source", "doc_id": "checklist", "kb_id": datasetID, "available_int": 1,
		"docnm_kwd": "运维清单.txt", "content_with_weight": "部署风险包括审计记录丢失和认证超时。",
	})
	wiki := wikiIntRow("risk-wiki", "concept", "deployment-risks", "部署风险", "运维", "统一认证与审计", 0)
	wiki["kb_id"], wiki["doc_id"] = datasetID, datasetID
	wiki["content_with_weight"] = "# 部署风险\n\n统一认证与审计"
	rows = append(rows, wiki)
	if _, err := de.InsertChunks(ctx, rows, index, datasetID, ""); err != nil {
		t.Fatal(err)
	}

	tool := agentic_rag.NewGraphExploreTool(tenantID, []string{datasetID})
	run := func(t *testing.T, args string, want ...string) string {
		t.Helper()
		result, err := tool.InvokableRun(ctx, args)
		if err != nil {
			t.Fatal(err)
		}
		for _, expected := range want {
			if !strings.Contains(result, expected) {
				t.Fatalf("missing %q in %s", expected, result)
			}
		}
		return result
	}
	t.Run("exact count and artifacts agree", func(t *testing.T) {
		result := run(t, `{"operation":"count","entity":"API 网关","direction":"out","relation_type":"depends_on"}`,
			`template_id="production" status="ok" complete="true" preview_truncated="false" neighbor_count="2"`,
			`template_id="secondary" status="ok" complete="true" preview_truncated="false" neighbor_count="1"`,
			`<relation from="API 网关" to="身份认证" type="depends_on" ref=`, `上线方案.txt`)
		if strings.Count(result, `<neighbor name="身份认证"/>`) != 1 {
			t.Fatal(result)
		}
		artifact, err := NewDatasetArtifactService().GetDatasetStructure(ctx, DatasetStructureGraphInput{
			TenantID: tenantID, DatasetID: datasetID, Kind: "graph", Keywords: "API 网关",
		})
		if err != nil {
			t.Fatal(err)
		}
		for _, template := range artifact.Templates {
			if template.TemplateID != production {
				continue
			}
			var names []string
			for _, node := range template.Entities {
				names = append(names, graphStr(node["name"]))
			}
			slices.Sort(names)
			if want := []string{"API 网关", "审计平台", "身份认证"}; !slices.Equal(names, want) {
				t.Fatalf("artifact names = %v, want %v", names, want)
			}
			return
		}
		t.Fatal("artifacts did not find the production graph")
	})
	t.Run("count spans edge pages", func(t *testing.T) {
		run(t, `{"operation":"count","entity":"高频服务","direction":"out"}`,
			`neighbor_count="2"`, `<neighbor name="身份认证"/>`, `<neighbor name="审计平台"/>`)
	})
	t.Run("relationship path", func(t *testing.T) {
		run(t, `{"operation":"path","entity":"入口网关","target":"模型服务","direction":"out","max_hops":2}`,
			`status="ok" complete="true"`, `<path_node name="身份认证"/>`, `<relation from="身份认证" to="模型服务" type="authorizes"`)
		run(t, `{"operation":"path","entity":"入口网关","target":"模型服务","direction":"out","max_hops":1}`, `status="no_path" complete="true"`)
	})
	t.Run("common relations", func(t *testing.T) {
		result := run(t, `{"operation":"common","entity":"API 网关","target":"模型服务","direction":"out","relation_type":"depends_on"}`,
			`neighbor_count="1"`, `<neighbor name="审计平台"/>`, `from="模型服务" to="审计平台"`)
		if strings.Contains(result, `<neighbor name="身份认证"/>`) {
			t.Fatal(result)
		}
	})
	t.Run("scope and ambiguity", func(t *testing.T) {
		result := run(t, `{"operation":"neighbors","entity":"API 网关","doc_scope":["deployment"]}`, `neighbor_count="1"`, `<neighbor name="身份认证"/>`)
		if strings.Contains(result, "限制组件") || strings.Contains(result, "独立监控") {
			t.Fatal(result)
		}
		run(t, `{"operation":"count","entity":"服务"}`, `status="ambiguous"`)
		run(t, `{"operation":"count","entity":"API 网关","dataset_ids":["outside"]}`, `outside the conversation`)
	})
	t.Run("thematic Wiki and original evidence", func(t *testing.T) {
		scope := wikisearch.PageScope{TenantID: tenantID, DatasetID: datasetID}
		pages, err := scope.SearchPages(ctx, de, []string{"部署风险"})
		if err != nil || len(pages) == 0 || pages[0].Title != "部署风险" {
			t.Fatalf("Wiki search returned %v, error %v", pages, err)
		}
		run(t, `{"operation":"neighbors","entity":"API 网关"}`, "身份认证", "审计平台", "上线窗口为 02:00")
		result, err := agentic_rag.NewGrepChunksTool([]string{datasetID}).InvokableRun(ctx,
			`{"query":"部署风险","intent":"找出其他文档所述的部署风险"}`)
		if err != nil || !strings.Contains(result, "审计记录丢失和认证超时") {
			t.Fatalf("cross-document evidence returned %s, error %v", result, err)
		}
	})
	t.Run("ordinary source fact", func(t *testing.T) {
		result, err := agentic_rag.NewGrepChunksTool([]string{datasetID}).InvokableRun(ctx, `{"query":"上线窗口","intent":"找到上线窗口的准确时间"}`)
		if err != nil || !strings.Contains(result, "上线窗口为 02:00") {
			t.Fatalf("source lookup returned %s, error %v", result, err)
		}
	})
}
