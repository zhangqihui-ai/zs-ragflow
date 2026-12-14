package document

import (
	"errors"
	"mime/multipart"
	"testing"

	"ragflow/internal/common"
	"ragflow/internal/dao"
	"ragflow/internal/entity"
	"ragflow/internal/permission"
)

func TestWorkspaceUploadQuotaRejectsWholeBatch(t *testing.T) {
	db := setupServiceTestDB(t)
	pushServiceDB(t, db)
	useFakeStorage(t)
	tenantID := "team"
	if err := db.Create(&entity.Tenant{ID: tenantID, StorageQuotaBytes: 10}).Error; err != nil {
		t.Fatal(err)
	}
	insertTestKB(t, "first-kb", tenantID, 0, 0, 0)
	insertTestKB(t, "second-kb", tenantID, 0, 0, 0)
	ctx := permission.WithIdentity(t.Context(), "user-1", tenantID)
	svc := testDocumentService(t)
	if err := svc.InsertDocument(ctx, &entity.Document{ID: "existing", KbID: "first-kb",
		Size: 4, Status: sptr("0"), ParserConfig: entity.JSONMap{}}); err != nil {
		t.Fatal(err)
	}
	kb, err := dao.NewKnowledgebaseDAO().GetByID(ctx, db, "second-kb")
	if err != nil {
		t.Fatal(err)
	}
	makeFile := func(name, content string) *multipart.FileHeader {
		return makeTestFileHeader(t, "file", name, []byte(content))
	}
	uploaded, _, err := svc.UploadLocalDocuments(ctx, kb, []*multipart.FileHeader{
		makeFile("one.txt", "012"), makeFile("two.txt", "3456"),
	}, "", nil)
	var coded *common.CodedError
	if len(uploaded) != 0 || !errors.As(err, &coded) || coded.Code != common.CodeBillingStorageInsufficient {
		t.Fatalf("over-quota batch = %v, %v", uploaded, err)
	}
	uploaded, failures, err := svc.UploadLocalDocuments(ctx, kb, []*multipart.FileHeader{makeFile("full.txt", "012345")}, "", nil)
	if err != nil || len(failures) != 0 || len(uploaded) != 1 {
		t.Fatalf("exact-quota upload = %v, %v, %v", uploaded, failures, err)
	}
	if err := db.Delete(&entity.Document{}, "id = ?", "existing").Error; err != nil {
		t.Fatal(err)
	}
	uploaded, failures, err = svc.UploadLocalDocuments(ctx, kb, []*multipart.FileHeader{makeFile("released.txt", "6789")}, "", nil)
	if err != nil || len(failures) != 0 || len(uploaded) != 1 {
		t.Fatalf("upload after deletion = %v, %v, %v", uploaded, failures, err)
	}
}

func TestWorkspaceQuotaRejectsSyncGrowth(t *testing.T) {
	svc, db, store, input := setupSyncDocumentTest(t, true)
	old := input
	old.SourceDocument.Blob = []byte("old content")
	existing := assertSyncDocumentState(t, db, store, old, "old-hash")
	if err := db.Model(&entity.Tenant{}).Where("id = ?", input.TaskContext.Knowledgebase.TenantID).
		Update("storage_quota_bytes", existing.Size).Error; err != nil {
		t.Fatal(err)
	}
	input.SourceDocument.Blob = append(input.SourceDocument.Blob, '!')
	if _, err := svc.Upsert(t.Context(), input); err == nil {
		t.Fatal("sync exceeded quota")
	} else {
		var coded *common.CodedError
		if !errors.As(err, &coded) || coded.Code != common.CodeBillingStorageInsufficient {
			t.Fatalf("sync error = %v", err)
		}
	}
	assertSyncDocumentState(t, db, store, old, "old-hash")
}

func TestWorkspaceQuotaRejectsFileLinkBatch(t *testing.T) {
	db := setupServiceTestDB(t)
	pushServiceDB(t, db)
	if err := db.Create(&entity.Tenant{ID: "team", StorageQuotaBytes: 5}).Error; err != nil {
		t.Fatal(err)
	}
	insertTestKB(t, "kb", "team", 0, 0, 0)
	for _, id := range []string{"file1", "file2"} {
		if err := db.Create(&entity.File{ID: id, ParentID: "root", TenantID: "team", CreatedBy: "user-1", Name: id + ".txt", Type: "doc", Size: 3}).Error; err != nil {
			t.Fatal(err)
		}
	}
	ctx := permission.WithIdentity(t.Context(), "user-1", "team")
	svc := NewFile2DocumentService()
	err := svc.LinkToDatasets(ctx, &LinkToDatasetsRequest{FileIDs: []string{"file1", "file2"}, KbIDs: []string{"kb"}}, "add")
	var coded *common.CodedError
	if !errors.As(err, &coded) || coded.Code != common.CodeBillingStorageInsufficient {
		t.Fatalf("file-link batch error = %v", err)
	}
	var count int64
	if err := db.Model(&entity.Document{}).Where("kb_id = ?", "kb").Count(&count).Error; err != nil || count != 0 {
		t.Fatalf("file-link batch left %d documents: %v", count, err)
	}
}
