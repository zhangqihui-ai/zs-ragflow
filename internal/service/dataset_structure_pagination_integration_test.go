//go:build integration

package service

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"testing"

	"ragflow/internal/common"
	"ragflow/internal/engine"
	"ragflow/internal/server"
)

func TestDatasetStructureDeepPagination_Integration(t *testing.T) {
	if err := common.InitLogger("info", common.FileOutput{}, ""); err != nil {
		t.Fatal(err)
	}
	config := os.Getenv("RAGFLOW_TEST_CONFIG")
	if config == "" {
		t.Skip("requires RAGFLOW_TEST_CONFIG with a real Elasticsearch service")
	}
	if err := server.Init(config); err != nil {
		t.Fatal(err)
	}
	ctx := t.Context()
	if err := engine.InitDocEngine(ctx); err != nil {
		t.Fatal(err)
	}
	setupCompilationGroupTestDB(t)

	docEngine := engine.Get()
	tenantID, datasetID := common.GenerateUUID(), common.GenerateUUID()
	index := wikiIndexName(tenantID)
	if err := docEngine.CreateChunkStore(ctx, index, datasetID, 1024, "naive", ""); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := docEngine.DropChunkStore(context.Background(), index, datasetID); err != nil {
			t.Errorf("drop test chunk store: %v", err)
		}
	})

	const total = 10400
	rows := make([]map[string]interface{}, 0, total)
	for i := range total {
		name, sourceID := fmt.Sprintf("entity-%05d", i), "three-kingdoms"
		if i == total-1 {
			name, sourceID = "宋江", "water-margin"
		}
		payload, err := json.Marshal(map[string]string{"name": name, "type": "person"})
		if err != nil {
			t.Fatal(err)
		}
		rows = append(rows, map[string]interface{}{
			"id": fmt.Sprintf("entity-%05d", i), "doc_id": datasetID, "scope_kwd": "dataset",
			"available_int": 1, "compile_kwd": "graph", "type_kwd": "entity",
			"compilation_template_ids": []string{"fixture-template"}, "source_doc_ids": []string{sourceID},
			"name_kwd": name, "content_with_weight": string(payload),
		})
	}
	if _, err := docEngine.InsertChunks(ctx, rows, index, datasetID, ""); err != nil {
		t.Fatal(err)
	}

	svc := NewDatasetArtifactService()
	input := DatasetStructureGraphInput{TenantID: tenantID, DatasetID: datasetID, Kind: "graph"}
	response, err := svc.GetDatasetStructure(ctx, input)
	if err != nil {
		t.Fatal(err)
	}
	if response.TotalEntities != total || response.ReturnedEntities != total || len(response.Templates) != 1 {
		t.Fatalf("expected all %d entities, returned %d of %d across %d templates",
			total, response.ReturnedEntities, response.TotalEntities, len(response.Templates))
	}
	input.Keywords = "宋江"
	response, err = svc.GetDatasetStructure(ctx, input)
	if err != nil {
		t.Fatal(err)
	}
	if len(response.Templates) != 1 || len(response.Templates[0].Entities) != 1 ||
		response.Templates[0].Entities[0]["name"] != "宋江" {
		t.Fatalf("expected the entity past the ordinary result window, got %+v", response)
	}
}
