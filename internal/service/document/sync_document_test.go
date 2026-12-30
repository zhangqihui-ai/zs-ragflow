package document

import (
	"context"
	"errors"
	"mime/multipart"
	"strings"
	"sync"
	"testing"
	"time"

	"ragflow/internal/common"
	"ragflow/internal/dao"
	"ragflow/internal/entity"
	"ragflow/internal/permission"
	"ragflow/internal/service"
	"ragflow/internal/service/file"
	"ragflow/internal/storage"
	syncerconnector "ragflow/internal/syncer/connector"

	"gorm.io/gorm"
)

type syncMetadataFaultEngine struct {
	fakeChatDocEngine
	err      error
	onUpdate func() error
}

func (e *syncMetadataFaultEngine) UpdateMetadata(context.Context, string, string, map[string]interface{}, string) error {
	if e.onUpdate != nil {
		return e.onUpdate()
	}
	return e.err
}

func setupSyncDocumentTest(t *testing.T, existing bool) (*DocumentService, *gorm.DB, *fakeUploadStorage, service.DocumentUpsertInput) {
	t.Helper()
	db := setupServiceTestDB(t)
	pushServiceDB(t, db)
	insertTestKB(t, "kb-sync", "tenant-1", 0, 0, 0)
	kb, err := dao.NewKnowledgebaseDAO().GetByID(t.Context(), db, "kb-sync")
	if err != nil {
		t.Fatal(err)
	}
	store := newFakeUploadStorage()
	factory := storage.GetStorageFactory()
	original := factory.GetStorage()
	factory.SetStorage(store)
	t.Cleanup(func() { factory.SetStorage(original) })
	svc := testDocumentService(t)
	input := service.DocumentUpsertInput{
		TaskContext: service.SyncTaskContext{Knowledgebase: *kb, Connector: entity.Connector{UserID: "user-1", TenantID: "tenant-1"}},
		SourceType:  "github_connector-1",
		DocumentID:  "doc-sync",
		SourceDocument: syncerconnector.SourceDocument{
			SourceID: "source-1", SemanticIdentifier: "source", Extension: ".txt",
			Fingerprint: "new-hash", Blob: []byte("new content"),
		},
	}
	if existing {
		old := input
		old.SourceDocument.Fingerprint = "old-hash"
		old.SourceDocument.Blob = []byte("old content")
		if _, err := svc.Upsert(t.Context(), old); err != nil {
			t.Fatalf("seed existing document: %v", err)
		}
	}
	return svc, db, store, input
}

func assertSyncDocumentState(t *testing.T, db *gorm.DB, store *fakeUploadStorage, input service.DocumentUpsertInput, hash string) *entity.Document {
	t.Helper()
	doc, err := dao.NewDocumentDAO().GetByID(t.Context(), db, input.DocumentID)
	if err != nil {
		t.Fatal(err)
	}
	if doc.ContentHash == nil || *doc.ContentHash != hash {
		t.Fatalf("fingerprint = %v, want %q", doc.ContentHash, hash)
	}
	if doc.Location == nil {
		t.Fatal("document has no storage location")
	}
	blob, err := store.Get(t.Context(), doc.KbID, *doc.Location)
	if err != nil || string(blob) != string(input.SourceDocument.Blob) {
		t.Fatalf("published blob = %q, err = %v", blob, err)
	}
	return doc
}

func TestSyncDocumentDownstreamFailurePreservesPublishedBlobAndRetries(t *testing.T) {
	for _, existing := range []bool{false, true} {
		for _, fault := range []string{"metadata", "fingerprint", "file-manager"} {
			if !existing && fault == "file-manager" {
				continue // Insert link failures roll the document back; covered separately.
			}
			name := "insert/" + fault
			if existing {
				name = "update/" + fault
			}
			t.Run(name, func(t *testing.T) {
				svc, db, store, input := setupSyncDocumentTest(t, existing)
				faultErr := errors.New("injected " + fault + " failure")
				engine := &syncMetadataFaultEngine{}
				if fault == "metadata" {
					input.SourceDocument.Metadata = map[string]interface{}{"category": "changed"}
					engine.err = faultErr
					svc.docEngine = engine
					svc.metadataSvc = service.NewMetadataServiceForTest(dao.NewKnowledgebaseDAO(), engine)
				} else {
					if err := db.Callback().Update().Before("gorm:update").Register("sync-fault", func(tx *gorm.DB) {
						updates, _ := tx.Statement.Dest.(map[string]interface{})
						if fault == "file-manager" && tx.Statement.Table == "file" ||
							fault == "fingerprint" && tx.Statement.Table == "document" && updates["content_hash"] == "new-hash" {
							tx.AddError(faultErr)
						}
					}); err != nil {
						t.Fatal(err)
					}
				}
				if _, err := svc.Upsert(t.Context(), input); !errors.Is(err, faultErr) {
					t.Fatalf("Upsert error = %v, want injected failure", err)
				}
				assertSyncDocumentState(t, db, store, input, "")
				// Both runner-level and connector-level skip checks use this persisted hash.
				fingerprints, err := service.NewGormDocumentStore().ListFingerprintsBySourceType(t.Context(), input.TaskContext.Knowledgebase.ID, input.SourceType)
				if err != nil || fingerprints[input.DocumentID] != "" {
					t.Fatalf("pending fingerprint snapshot = %v, err = %v", fingerprints, err)
				}
				engine.err = nil
				if fault != "metadata" {
					if err := db.Callback().Update().Remove("sync-fault"); err != nil {
						t.Fatal(err)
					}
				}
				result, err := svc.Upsert(t.Context(), input)
				if err != nil || result.Action != service.DocumentActionUpdated {
					t.Fatalf("retry = %+v, err = %v", result, err)
				}
				doc := assertSyncDocumentState(t, db, store, input, "new-hash")
				location := *doc.Location
				count := len(store.objects)
				result, err = svc.Upsert(t.Context(), input)
				if err != nil || result.Action != service.DocumentActionSkipped {
					t.Fatalf("unchanged successful sync = %+v, err = %v", result, err)
				}
				if doc = assertSyncDocumentState(t, db, store, input, "new-hash"); *doc.Location != location || len(store.objects) != count {
					t.Fatal("unchanged successful sync rewrote the blob")
				}
			})
		}
	}
}

func TestSyncDocumentRunningParseRetryAndSourceRevert(t *testing.T) {
	for _, revert := range []bool{false, true} {
		name := "same-revision"
		if revert {
			name = "source-reverted"
		}
		t.Run(name, func(t *testing.T) {
			svc, db, store, input := setupSyncDocumentTest(t, true)
			input.AutoParse = true
			insertTestIngestionTaskWithStatus(t, "old-task", "tenant-1", input.DocumentID, "kb-sync", common.RUNNING)
			for attempt := 0; attempt < 2; attempt++ {
				if _, err := svc.Upsert(t.Context(), input); err == nil || !strings.Contains(err.Error(), common.RUNNING) {
					t.Fatalf("running parse Upsert = %v", err)
				}
				assertSyncDocumentState(t, db, store, input, "")
			}
			if err := db.Model(&entity.IngestionTask{}).Where("id = ?", "old-task").Update("status", common.COMPLETED).Error; err != nil {
				t.Fatal(err)
			}
			if revert {
				input.SourceDocument.Fingerprint = "old-hash"
				input.SourceDocument.Blob = []byte("old content")
			}
			svc.purgeTaskState = func(context.Context, string) error { return nil }
			publisher := &recordingTaskPublisher{}
			svc.ingestionTaskSvc.SetTaskPublisher(publisher)
			result, err := svc.Upsert(t.Context(), input)
			if err != nil || result.Action != service.DocumentActionUpdated {
				t.Fatalf("terminal task retry = %+v, err = %v", result, err)
			}
			assertSyncDocumentState(t, db, store, input, input.SourceDocument.Fingerprint)
			if len(publisher.messages) != 1 || publisher.messages[0].TaskID == "old-task" {
				t.Fatalf("replacement parse publications = %#v", publisher.messages)
			}
			if result, err = svc.Upsert(t.Context(), input); err != nil || result.Action != service.DocumentActionSkipped || len(publisher.messages) != 1 {
				t.Fatalf("unchanged parse retry = %+v, err = %v, publications = %d", result, err, len(publisher.messages))
			}
		})
	}
}

func TestSyncDocumentInsertLinkRollbackCleanup(t *testing.T) {
	for _, rollbackFails := range []bool{false, true} {
		name := "rollback-success"
		if rollbackFails {
			name = "rollback-failure"
		}
		t.Run(name, func(t *testing.T) {
			svc, db, store, input := setupSyncDocumentTest(t, false)
			if err := db.Callback().Create().Before("gorm:create").Register("link-fault", func(tx *gorm.DB) {
				if file, ok := tx.Statement.Dest.(*entity.File); ok && file.Type != "folder" {
					tx.AddError(errors.New("file link failed"))
				}
			}); err != nil {
				t.Fatal(err)
			}
			if rollbackFails {
				if err := db.Callback().Delete().Before("gorm:delete").Register("rollback-fault", func(tx *gorm.DB) {
					if tx.Statement.Table == "document" {
						tx.AddError(errors.New("rollback failed"))
					}
				}); err != nil {
					t.Fatal(err)
				}
			}
			if _, err := svc.Upsert(t.Context(), input); err == nil {
				t.Fatal("expected file link failure")
			}
			if rollbackFails {
				assertSyncDocumentState(t, db, store, input, "")
			} else if len(store.objects) != 0 {
				t.Fatalf("rolled-back document left %d unreferenced blobs", len(store.objects))
			}
		})
	}
}

func TestSyncDocumentConcurrentPublicationCannotAcknowledgeAnotherRevision(t *testing.T) {
	svc, db, store, input := setupSyncDocumentTest(t, true)
	input.SourceDocument.Metadata = map[string]interface{}{"category": "changed"}
	replacementLocation := "sync/concurrent.txt"
	engine := &syncMetadataFaultEngine{onUpdate: func() error {
		if err := store.Put(t.Context(), "kb-sync", replacementLocation, []byte("another revision")); err != nil {
			return err
		}
		return db.Model(&entity.Document{}).Where("id = ?", input.DocumentID).
			Updates(map[string]interface{}{"location": replacementLocation, "content_hash": ""}).Error
	}}
	svc.docEngine = engine
	svc.metadataSvc = service.NewMetadataServiceForTest(dao.NewKnowledgebaseDAO(), engine)
	if _, err := svc.Upsert(t.Context(), input); err == nil || !strings.Contains(err.Error(), "changed before") {
		t.Fatalf("concurrent publication Upsert = %v", err)
	}
	input.SourceDocument.Blob = []byte("another revision")
	doc := assertSyncDocumentState(t, db, store, input, "")
	if *doc.Location != replacementLocation {
		t.Fatalf("location = %q, want concurrent revision", *doc.Location)
	}
}

func TestSyncDocumentCleanupPreservesBlobWhenReferenceLookupFails(t *testing.T) {
	svc, db, store, input := setupSyncDocumentTest(t, true)
	store.afterPut = func() {
		if err := db.Callback().Query().Before("gorm:query").Register("lookup-fault", func(tx *gorm.DB) {
			if tx.Statement.Table == "document" {
				tx.AddError(errors.New("reference lookup unavailable"))
			}
		}); err != nil {
			t.Fatal(err)
		}
	}
	if err := db.Callback().Update().Before("gorm:update").Register("update-fault", func(tx *gorm.DB) {
		if tx.Statement.Table == "document" {
			tx.AddError(errors.New("update unavailable"))
		}
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Upsert(t.Context(), input); err == nil {
		t.Fatal("expected update failure")
	}
	if len(store.objects) != 2 {
		t.Fatalf("unknown publication state removed a blob: objects = %d", len(store.objects))
	}
}

func TestSyncDocumentSerializesMetadataAcrossRevisions(t *testing.T) {
	for _, existing := range []bool{false, true} {
		name := "new-document"
		if existing {
			name = "existing-document"
		}
		t.Run(name, func(t *testing.T) {
			first, db, store, input := setupSyncDocumentTest(t, existing)
			second := testDocumentService(t)
			firstEntered := make(chan struct{})
			releaseFirst := make(chan struct{})
			var releaseOnce sync.Once
			release := func() { releaseOnce.Do(func() { close(releaseFirst) }) }
			defer release()
			var mu sync.Mutex
			metadata := ""
			firstEngine := &syncMetadataFaultEngine{onUpdate: func() error {
				close(firstEntered)
				<-releaseFirst
				mu.Lock()
				metadata = "first"
				mu.Unlock()
				return nil
			}}
			secondEngine := &syncMetadataFaultEngine{onUpdate: func() error {
				mu.Lock()
				metadata = "second"
				mu.Unlock()
				return nil
			}}
			first.docEngine = firstEngine
			first.metadataSvc = service.NewMetadataServiceForTest(dao.NewKnowledgebaseDAO(), firstEngine)
			second.docEngine = secondEngine
			second.metadataSvc = service.NewMetadataServiceForTest(dao.NewKnowledgebaseDAO(), secondEngine)
			input.SourceDocument.Metadata = map[string]interface{}{"revision": "first"}
			firstResult := make(chan error, 1)
			go func() { _, err := first.Upsert(t.Context(), input); firstResult <- err }()
			select {
			case <-firstEntered:
			case <-time.After(5 * time.Second):
				t.Fatal("first revision did not reach metadata")
			}
			next := input
			next.SourceDocument.Fingerprint = "second-hash"
			next.SourceDocument.Blob = []byte("second content")
			next.SourceDocument.Metadata = map[string]interface{}{"revision": "second"}
			secondStarted := make(chan struct{})
			secondResult := make(chan error, 1)
			go func() {
				close(secondStarted)
				_, err := second.Upsert(t.Context(), next)
				secondResult <- err
			}()
			<-secondStarted
			select {
			case err := <-secondResult:
				t.Fatalf("second revision escaped the first revision's metadata barrier: %v", err)
			case <-time.After(100 * time.Millisecond):
			}
			release()
			for _, result := range []<-chan error{firstResult, secondResult} {
				select {
				case err := <-result:
					if err != nil {
						t.Fatal(err)
					}
				case <-time.After(5 * time.Second):
					t.Fatal("serialized revision did not finish")
				}
			}
			assertSyncDocumentState(t, db, store, next, "second-hash")
			mu.Lock()
			defer mu.Unlock()
			if metadata != "second" {
				t.Fatalf("acknowledged second revision has stale metadata %q", metadata)
			}
		})
	}
}

func TestSyncDocumentAcknowledgesCompletedWorkAfterCancellation(t *testing.T) {
	svc, db, store, input := setupSyncDocumentTest(t, true)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	engine := &syncMetadataFaultEngine{onUpdate: func() error { cancel(); return nil }}
	svc.docEngine = engine
	svc.metadataSvc = service.NewMetadataServiceForTest(dao.NewKnowledgebaseDAO(), engine)
	input.SourceDocument.Metadata = map[string]interface{}{"revision": "new"}
	result, err := svc.Upsert(ctx, input)
	if err != nil || result.Action != service.DocumentActionUpdated {
		t.Fatalf("completed dependent work was not acknowledged: result = %+v err = %v", result, err)
	}
	assertSyncDocumentState(t, db, store, input, "new-hash")
}

func TestSyncDocumentAcknowledgesParseEnqueueAfterCancellation(t *testing.T) {
	svc, db, store, input := setupSyncDocumentTest(t, true)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	publisher := &recordingTaskPublisher{}
	svc.ingestionTaskSvc.SetTaskPublisher(publisher)
	input.AutoParse = true
	// Cancel at the final fingerprint write, after StartParseDocuments has
	// completed both publication and its scheduled-state bookkeeping.
	if err := db.Callback().Update().Before("gorm:update").Register("cancel-before-ack", func(tx *gorm.DB) {
		updates, _ := tx.Statement.Dest.(map[string]interface{})
		if tx.Statement.Table == "document" && updates["content_hash"] == input.SourceDocument.Fingerprint {
			cancel()
		}
	}); err != nil {
		t.Fatal(err)
	}
	result, err := svc.Upsert(ctx, input)
	if err != nil || result.Action != service.DocumentActionUpdated {
		t.Fatalf("successful enqueue was not acknowledged: result = %+v err = %v", result, err)
	}
	assertSyncDocumentState(t, db, store, input, "new-hash")
	if len(publisher.messages) != 1 {
		t.Fatalf("parse publications = %d, want 1", len(publisher.messages))
	}
	task, err := svc.ingestionTaskDAO.GetByID(t.Context(), db, publisher.messages[0].TaskID)
	if err != nil {
		t.Fatalf("load enqueued ingestion task: %v", err)
	}
	if task.UserID != input.TaskContext.Connector.UserID {
		t.Fatalf("ingestion task user id = %q, want connector owner %q", task.UserID, input.TaskContext.Connector.UserID)
	}
	result, err = svc.Upsert(t.Context(), input)
	if err != nil || result.Action != service.DocumentActionSkipped || len(publisher.messages) != 1 {
		t.Fatalf("completed revision retried enqueue: result = %+v err = %v publications = %d", result, err, len(publisher.messages))
	}
}

func TestSyncDocumentAutoParseRejectsMissingConnectorOwner(t *testing.T) {
	svc, db, _, input := setupSyncDocumentTest(t, false)
	input.AutoParse = true
	input.TaskContext.Connector.UserID = ""
	publisher := &recordingTaskPublisher{}
	svc.ingestionTaskSvc.SetTaskPublisher(publisher)

	if _, err := svc.Upsert(t.Context(), input); err == nil || !strings.Contains(err.Error(), "no owner user_id") {
		t.Fatalf("Upsert error = %v, want missing connector owner", err)
	}
	if len(publisher.messages) != 0 {
		t.Fatalf("parse publications = %d, want none", len(publisher.messages))
	}
	var taskCount int64
	if err := db.Model(&entity.IngestionTask{}).Where("document_id = ?", input.DocumentID).Count(&taskCount).Error; err != nil {
		t.Fatal(err)
	}
	if taskCount != 0 {
		t.Fatalf("ingestion tasks = %d, want none", taskCount)
	}
}

func TestSyncDocumentReenqueuesParseWithConnectorOwner(t *testing.T) {
	svc, db, _, input := setupSyncDocumentTest(t, true)
	publisher := &recordingTaskPublisher{}
	svc.ingestionTaskSvc.SetTaskPublisher(publisher)

	if _, err := svc.Upsert(t.Context(), input); err != nil {
		t.Fatalf("sync document before parse retry: %v", err)
	}
	input.AutoParse = true
	result, err := svc.Upsert(t.Context(), input)
	if err != nil || result.Action != service.DocumentActionSkipped {
		t.Fatalf("parse retry = %+v, err = %v", result, err)
	}
	if len(publisher.messages) != 1 {
		t.Fatalf("parse publications = %d, want 1", len(publisher.messages))
	}
	task, err := svc.ingestionTaskDAO.GetByID(t.Context(), db, publisher.messages[0].TaskID)
	if err != nil {
		t.Fatalf("load enqueued ingestion task: %v", err)
	}
	if task.UserID != input.TaskContext.Connector.UserID {
		t.Fatalf("ingestion task user id = %q, want connector owner %q", task.UserID, input.TaskContext.Connector.UserID)
	}
}

func TestSyncDocumentParseContextUsesConnectorIdentity(t *testing.T) {
	ctx := permission.WithIdentity(t.Context(), "request-user", "request-tenant")
	parseCtx, err := syncDocumentParseContext(ctx, service.SyncTaskContext{
		Connector: entity.Connector{ID: "connector-1", UserID: "connector-owner", TenantID: "connector-tenant"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if got := permission.UserIDFromContext(parseCtx); got != "connector-owner" {
		t.Fatalf("parse context user id = %q, want connector-owner", got)
	}
	if got := permission.TenantIDFromContext(parseCtx); got != "connector-tenant" {
		t.Fatalf("parse context tenant id = %q, want connector-tenant", got)
	}
}

func TestFolderBindingManualUpload(t *testing.T) {
	s, db, _, in := setupSyncDocumentTest(t, false)
	c := in.TaskContext.Connector
	ctx := permission.WithIdentity(t.Context(), c.UserID, c.TenantID)
	publisher := &recordingTaskPublisher{}
	s.ingestionTaskSvc.SetTaskPublisher(publisher)
	linker := NewFile2DocumentService()
	linker.documentSvc = s
	root := entity.File{ID: "root", ParentID: "root", Name: "root", Type: "folder", TenantID: c.TenantID, CreatedBy: c.UserID, UserID: c.UserID}
	if err := db.Create(&root).Error; err != nil {
		t.Fatal(err)
	}
	req := &LinkToDatasetsRequest{FileIDs: []string{root.ID}, KbIDs: []string{"kb-sync"}}
	if err := linker.LinkToDatasets(ctx, req, "add"); err != nil {
		t.Fatal(err)
	}
	header := makeTestFileHeader(t, "file", "note.txt", []byte("hello"))
	header.Filename = "sub/note.txt"
	uploaded, err := file.NewFileService(s).UploadFile(ctx, root.ID, []*multipart.FileHeader{header}, 1024, linker.LinkUploadedFile)
	if err != nil || len(uploaded) != 1 || uploaded[0]["parent_id"] == root.ID || len(publisher.messages) != 1 {
		t.Fatalf("upload %+v, tasks %d: %v", uploaded, len(publisher.messages), err)
	}
	if err := linker.LinkToDatasets(ctx, req, "add"); err != nil || len(publisher.messages) != 1 {
		t.Fatalf("duplicate bind, tasks %d: %v", len(publisher.messages), err)
	}
}

func TestManagedSourceFolderInheritance(t *testing.T) {
	s, db, _, in := setupSyncDocumentTest(t, false)
	if err := db.AutoMigrate(&entity.SyncLogs{}, &entity.Connector{}, &entity.Connector2Kb{}); err != nil {
		t.Fatal(err)
	}
	publisher := &recordingTaskPublisher{}
	s.ingestionTaskSvc.SetTaskPublisher(publisher)
	c := &in.TaskContext.Connector
	c.ID, c.Source, c.TargetFolderID = "connector", "minio", "root"
	c.Config = entity.ConnectorConfig{}
	in.SourceType = service.SourceType(c.Source, c.ID)
	in.TaskContext.Knowledgebase = entity.Knowledgebase{}
	in.TaskContext.Task = entity.SyncLogs{ID: "running", ConnectorID: c.ID, Status: dao.SyncStatusRunning}
	in.SourceDocument.SemanticIdentifier = "docs / nested / guide.txt"
	for _, row := range []any{c, &in.TaskContext.Task, &entity.File{ID: "root", Name: "root", ParentID: "root", CreatedBy: c.UserID, UserID: c.UserID, TenantID: c.TenantID, Type: "folder"}} {
		if err := db.Create(row).Error; err != nil {
			t.Fatal(err)
		}
	}
	ctx := permission.WithIdentity(t.Context(), c.UserID, c.TenantID)
	linker := NewFile2DocumentService()
	linker.documentSvc = s
	req := &LinkToDatasetsRequest{FileIDs: []string{"root"}, KbIDs: []string{"kb-sync"}}
	bind := func() {
		t.Helper()
		if err := linker.LinkToDatasets(ctx, req, "add"); err != nil {
			t.Fatal(err)
		}
	}
	bind()
	syncFile := func(action string, tasks int) string {
		t.Helper()
		got, err := s.Upsert(ctx, in)
		if err != nil || len(got.Targets) != 1 || got.Targets[0].Action != action || len(publisher.messages) != tasks {
			t.Fatalf("sync %+v tasks %d: %v", got, len(publisher.messages), err)
		}
		return got.Targets[0].DocumentID
	}
	id := syncFile(service.DocumentActionAdded, 1)
	bind()
	if err := db.Create(&entity.Connector2Kb{ID: "also-direct", KbID: "kb-sync", ConnectorID: c.ID}).Error; err != nil {
		t.Fatal(err)
	}
	syncFile(service.DocumentActionSkipped, 1)
	// Previously linked files use local storage and do not carry a fingerprint.
	if err := db.Model(&entity.Document{}).Where("id = ?", id).Updates(map[string]any{"source_type": "local", "content_hash": ""}).Error; err != nil {
		t.Fatal(err)
	}
	syncFile(service.DocumentActionSkipped, 1)
	in.SourceDocument.Blob = []byte("new version")
	if syncFile(service.DocumentActionUpdated, 2) != id {
		t.Fatal("changed file created a second document")
	}
	syncFile(service.DocumentActionSkipped, 2)
}

func TestManagedSourceLifecycle(t *testing.T) {
	s, db, store, in := setupSyncDocumentTest(t, false)
	if err := db.AutoMigrate(&entity.SyncLogs{}, &entity.Connector{}, &entity.Connector2Kb{}); err != nil {
		t.Fatal(err)
	}
	c := &in.TaskContext.Connector
	c.ID = "connector-1"
	c.Config = entity.ConnectorConfig{}
	in.SourceType = service.SourceType("github", c.ID)
	c.Source = "github"
	c.TargetFolderID = "folder"
	in.TaskContext.Knowledgebase = entity.Knowledgebase{}
	in.TaskContext.Task = entity.SyncLogs{ID: "running", ConnectorID: c.ID, Status: dao.SyncStatusRunning}
	for _, row := range []any{c, &in.TaskContext.Task, &entity.File{ID: "folder", Name: "folder", ParentID: "folder", CreatedBy: c.UserID, UserID: c.UserID, TenantID: c.TenantID, Type: "folder"}, &entity.File{ID: "manual", Name: "source.txt", ParentID: "folder", TenantID: c.TenantID, Type: "txt"}} {
		if err := db.Create(row).Error; err != nil {
			t.Fatal(err)
		}
	}
	ctx := t.Context()
	got, err := s.Upsert(ctx, in)
	if err != nil || got.Action != service.DocumentActionAdded {
		t.Fatalf("first sync %v: %v", got, err)
	}
	var f entity.File
	if err := db.First(&f, "id = ?", in.DocumentID).Error; err != nil || f.Name == "source.txt" || f.Location == nil {
		t.Fatalf("file %v: %v", f, err)
	}
	blob, err := store.Get(ctx, "folder", *f.Location)
	if err != nil || string(blob) != "new content" {
		t.Fatalf("blob %q: %v", blob, err)
	}
	insertTestKB(t, "other", c.TenantID, 0, 0, 0)
	for _, id := range []string{"kb-sync", "other"} {
		if err := db.Create(&entity.Connector2Kb{ID: id, KbID: id, ConnectorID: c.ID, AutoParse: "0"}).Error; err != nil {
			t.Fatal(err)
		}
	}
	for _, want := range []string{service.DocumentActionAdded, service.DocumentActionSkipped} {
		got, err := s.Upsert(ctx, in)
		if err != nil {
			t.Fatal(err)
		}
		if len(got.Targets) != 2 || got.Targets[0].ID == got.Targets[1].ID || got.Targets[0].Action != want || got.Targets[1].Action != want {
			t.Fatalf("target log: %+v", got.Targets)
		}
		for _, target := range got.Targets {
			var doc entity.Document
			if err := db.Take(&doc, "id = ? AND kb_id = ?", target.DocumentID, target.ID).Error; err != nil {
				t.Fatalf("missing target document for %+v: %v", target, err)
			}
		}
	}
	var n int64
	if err := db.Model(&entity.File2Document{}).Where("file_id = ?", f.ID).Count(&n).Error; err != nil || n != 2 {
		t.Fatalf("want two links, got %d: %v", n, err)
	}
	in.SourceDocument.Blob = []byte("changed")
	if got, err = s.Upsert(ctx, in); err != nil || got.Action != service.DocumentActionUpdated {
		t.Fatalf("update %v: %v", got, err)
	}
	if err := db.Model(&in.TaskContext.Task).Update("status", dao.SyncStatusCancel).Error; err != nil {
		t.Fatal(err)
	}
	in.DocumentID = "late"
	if _, err = s.Upsert(ctx, in); err == nil {
		t.Fatal("late write accepted")
	}
	if err := db.Model(&entity.File{}).Where("connector_id = ?", c.ID).Count(&n).Error; err != nil || n != 1 {
		t.Fatalf("file count %d: %v", n, err)
	}
}

func TestManagedSourceSkipsMovedFile(t *testing.T) {
	s, db, store, in := setupSyncDocumentTest(t, false)
	if err := db.AutoMigrate(&entity.SyncLogs{}, &entity.Connector{}, &entity.Connector2Kb{}); err != nil {
		t.Fatal(err)
	}
	c := &in.TaskContext.Connector
	c.ID = "connector-moved"
	c.Config = entity.ConnectorConfig{}
	in.SourceType = service.SourceType("github", c.ID)
	c.Source = "github"
	c.TargetFolderID = "folder"
	in.TaskContext.Knowledgebase = entity.Knowledgebase{}
	in.TaskContext.Task = entity.SyncLogs{ID: "running", ConnectorID: c.ID, Status: dao.SyncStatusRunning}
	for _, row := range []any{
		c,
		&in.TaskContext.Task,
		&entity.File{ID: "folder", Name: "folder", ParentID: "folder", CreatedBy: c.UserID, UserID: c.UserID, TenantID: c.TenantID, Type: "folder"},
		&entity.File{ID: "other-folder", Name: "other", ParentID: "other-folder", CreatedBy: c.UserID, UserID: c.UserID, TenantID: c.TenantID, Type: "folder"},
	} {
		if err := db.Create(row).Error; err != nil {
			t.Fatal(err)
		}
	}
	ctx := t.Context()
	got, err := s.Upsert(ctx, in)
	if err != nil || got.Action != service.DocumentActionAdded {
		t.Fatalf("initial sync %+v: %v", got, err)
	}
	var before entity.File
	if err := db.First(&before, "id = ?", in.DocumentID).Error; err != nil || before.Location == nil {
		t.Fatalf("load synced file %+v: %v", before, err)
	}
	origLoc := *before.Location
	objCount := len(store.objects)
	if err := db.Model(&entity.File{}).Where("id = ?", in.DocumentID).Update("parent_id", "other-folder").Error; err != nil {
		t.Fatal(err)
	}
	in.SourceDocument.Blob = []byte("updated after move")
	got, err = s.Upsert(ctx, in)
	if err != nil {
		t.Fatalf("expected moved file sync to skip gracefully, got error: %v", err)
	}
	if got.Action != service.DocumentActionSkipped || len(got.Targets) != 1 || got.Targets[0].Action != "retained" {
		t.Fatalf("unexpected moved file result: %+v", got)
	}
	var after entity.File
	if err := db.First(&after, "id = ?", in.DocumentID).Error; err != nil {
		t.Fatal(err)
	}
	if after.ParentID != "other-folder" || after.Location == nil || *after.Location != origLoc {
		t.Fatalf("moved file was modified: %+v", after)
	}
	if len(store.objects) != objCount {
		t.Fatalf("expected no extra blob written, before=%d after=%d", objCount, len(store.objects))
	}
}

func TestManagedSourcePreservesSubdirectoriesAndPrunes(t *testing.T) {
	s, db, store, in := setupSyncDocumentTest(t, false)
	if err := db.AutoMigrate(&entity.SyncLogs{}, &entity.Connector{}, &entity.Connector2Kb{}); err != nil {
		t.Fatal(err)
	}
	c := &in.TaskContext.Connector
	c.ID = "connector-nested"
	c.Config = entity.ConnectorConfig{}
	in.SourceType = service.SourceType("minio", c.ID)
	c.Source = "minio"
	c.TargetFolderID = "root-sync"
	in.TaskContext.Knowledgebase = entity.Knowledgebase{}
	in.TaskContext.Task = entity.SyncLogs{ID: "running", ConnectorID: c.ID, Status: dao.SyncStatusRunning}
	in.SourceDocument.SemanticIdentifier = "docs / ops-runbook.md"
	in.SourceDocument.Extension = ".md"
	in.SourceDocument.Blob = []byte("# Runbook")
	for _, row := range []any{
		c,
		&in.TaskContext.Task,
		&entity.File{ID: "root-sync", Name: "minio-zqh", ParentID: "root-sync", CreatedBy: c.UserID, UserID: c.UserID, TenantID: c.TenantID, Type: "folder"},
	} {
		if err := db.Create(row).Error; err != nil {
			t.Fatal(err)
		}
	}
	ctx := t.Context()
	got, err := s.Upsert(ctx, in)
	if err != nil || got.Action != service.DocumentActionAdded {
		t.Fatalf("nested sync %+v: %v", got, err)
	}
	var sub entity.File
	if err := db.Where("parent_id = ? AND name = ? AND type = ?", "root-sync", "docs", "folder").First(&sub).Error; err != nil {
		t.Fatalf("expected docs subfolder: %v", err)
	}
	var f entity.File
	if err := db.Where("id = ?", in.DocumentID).First(&f).Error; err != nil {
		t.Fatalf("load nested file: %v", err)
	}
	if f.ParentID != sub.ID || f.Name != "ops-runbook.md" || f.Location == nil {
		t.Fatalf("unexpected nested file: %+v (sub=%s)", f, sub.ID)
	}
	blob, err := store.Get(ctx, sub.ID, *f.Location)
	if err != nil || string(blob) != "# Runbook" {
		t.Fatalf("expected blob in subfolder bucket %s: %q err=%v", sub.ID, blob, err)
	}
	// Prune with empty retain set removes nested file AND empty connector-owned subfolder.
	n, err := service.NewSyncPruneService(s, nil).DeleteStale(ctx, in.TaskContext, map[string]struct{}{})
	if err != nil || n != 1 {
		t.Fatalf("prune nested removed=%d err=%v", n, err)
	}
	var remaining int64
	if err := db.Model(&entity.File{}).Where("id IN ?", []string{f.ID, sub.ID}).Count(&remaining).Error; err != nil || remaining != 0 {
		t.Fatalf("expected nested file and empty docs folder removed, remaining=%d err=%v", remaining, err)
	}
}

func TestManagedPruneOnlyOwnFiles(t *testing.T) {
	s, db, _, in := setupSyncDocumentTest(t, false)
	if err := db.AutoMigrate(&entity.SyncLogs{}, &entity.Connector{}, &entity.Connector2Kb{}); err != nil {
		t.Fatal(err)
	}
	c := &in.TaskContext.Connector
	c.ID = "source"
	c.TargetFolderID = "folder"
	c.Source = "github"
	c.Config = entity.ConnectorConfig{}
	in.TaskContext.Task = entity.SyncLogs{ID: "prune", ConnectorID: c.ID, TaskType: "prune", Status: dao.SyncStatusRunning}
	if err := db.Create(&in.TaskContext.Task).Error; err != nil {
		t.Fatal(err)
	}
	for id, owner := range map[string]string{"manual": "", "another": "other", "keep": "source", "stale": "source", "shared": "source"} {
		if err := db.Create(&entity.File{ID: id, ParentID: "folder", TenantID: c.TenantID, CreatedBy: c.UserID, Name: id + ".txt", Type: "txt", ConnectorID: owner}).Error; err != nil {
			t.Fatal(err)
		}
	}
	fileID, docID := "shared", "manualDoc"
	if err := db.Create(&entity.File2Document{ID: "link", FileID: &fileID, DocumentID: &docID}).Error; err != nil {
		t.Fatal(err)
	}
	n, err := service.NewSyncPruneService(s, nil).DeleteStale(t.Context(), in.TaskContext, map[string]struct{}{"keep": {}})
	if err != nil || n != 1 {
		t.Fatalf("prune removed %d: %v", n, err)
	}
	var count int64
	if err := db.Model(&entity.File{}).Where("id <> ?", "stale").Count(&count).Error; err != nil || count != 4 {
		t.Fatalf("remaining %d: %v", count, err)
	}
}
