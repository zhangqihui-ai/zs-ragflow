package service

import (
	"encoding/json"
	"fmt"
	"testing"

	"ragflow/internal/entity"
	syncerconnector "ragflow/internal/syncer/connector"
)

func TestSyncStatsDetailAndConnectorLogJSON(t *testing.T) {
	var stats SyncStats
	doc := syncerconnector.SourceDocument{
		SourceID:           "mysql:mydb:table:device",
		SemanticIdentifier: "device",
		Extension:          ".xlsx",
		SizeBytes:          2048,
		Metadata: map[string]any{
			"database":     "mydb",
			"table":        "device",
			"row_count":    "120",
			"column_count": "4",
			"columns":      "id, name, ip, status",
			"part":         "1",
		},
	}
	res := DocumentUpsertResult{DocID: "doc-1", Action: DocumentActionUpdated}
	stats.AddResult(res)
	stats.RecordDocument(doc, res)

	raw := stats.EncodeDetailJSON()
	if raw == "" {
		t.Fatal("EncodeDetailJSON() returned empty string")
	}

	logRow := entity.ConnectorSyncLog{
		ID:               "log-1",
		TaskType:         "sync",
		TotalDocsIndexed: 1,
		SyncDetailRaw:    &raw,
	}
	encoded, err := json.Marshal(logRow)
	if err != nil {
		t.Fatalf("MarshalJSON failed: %v", err)
	}
	var decoded struct {
		SyncDetail *entity.SyncLogDetail `json:"sync_detail"`
	}
	if err := json.Unmarshal(encoded, &decoded); err != nil {
		t.Fatalf("unmarshal failed: %v", err)
	}
	if decoded.SyncDetail == nil || len(decoded.SyncDetail.Items) != 1 {
		t.Fatalf("sync_detail = %+v", decoded.SyncDetail)
	}
	item := decoded.SyncDetail.Items[0]
	if item.Name != "device.xlsx" ||
		item.Table != "device" ||
		item.Database != "mydb" ||
		item.Action != DocumentActionUpdated ||
		item.RowCount != 120 ||
		item.ColumnCount != 4 ||
		item.Columns != "id, name, ip, status" ||
		item.Part != 1 ||
		item.SizeBytes != 2048 {
		t.Fatalf("item = %+v", item)
	}

	// Verify truncation cap at maxSyncLogDetailItems.
	var large SyncStats
	for i := 0; i < maxSyncLogDetailItems+5; i++ {
		large.RecordDocument(syncerconnector.SourceDocument{
			SourceID:           fmt.Sprintf("mysql:mydb:table:t_%d", i),
			SemanticIdentifier: fmt.Sprintf("t_%d", i),
			Extension:          ".xlsx",
		}, DocumentUpsertResult{Action: DocumentActionAdded})
	}
	if len(large.Items) != maxSyncLogDetailItems || large.Truncated != 5 {
		t.Fatalf("large items=%d truncated=%d, want %d and 5", len(large.Items), large.Truncated, maxSyncLogDetailItems)
	}
}
