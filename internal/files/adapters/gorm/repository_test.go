package gormadapter_test

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"
	"admin/internal/files"
	gormadapter "admin/internal/files/adapters/gorm"
	"admin/internal/files/application"
	"admin/internal/files/domain"
	"admin/internal/uploadsecurity"
	"admin/testsupport/testutil"
)

func TestRepositoryPersistsFilesWithoutLegacyModels(t *testing.T) {
	db := testutil.OpenIsolatedSQLite(t)
	if err := db.AutoMigrate(files.Models()...); err != nil {
		t.Fatalf("migrate Files models: %v", err)
	}
	repository := gormadapter.NewRepository(db)
	ctx := context.Background()
	createdAt := time.Date(2026, 6, 1, 10, 0, 0, 0, time.UTC)
	file := domain.File{Name: "report.pdf", Bucket: "files", ObjectName: "managed.pdf", ContentType: "application/pdf", Size: 41, UploaderID: 9, ValidationStatus: domain.ValidationStatusLegacyUnverified, CreatedAt: createdAt}
	if err := repository.Create(ctx, &file); err != nil {
		t.Fatalf("create file: %v", err)
	}
	if file.ID == 0 {
		t.Fatal("created file ID is zero")
	}

	loaded, err := repository.FindByID(ctx, file.ID)
	if err != nil || loaded.ObjectName != file.ObjectName || loaded.UploaderID != 9 {
		t.Fatalf("loaded file = %#v err=%v", loaded, err)
	}
	list, total, err := repository.List(ctx, 1, 10, "managed")
	if err != nil || total != 1 || len(list) != 1 || list[0].ID != file.ID {
		t.Fatalf("list = %#v total=%d err=%v", list, total, err)
	}
	if err := repository.UpdateName(ctx, file.ID, "renamed.pdf"); err != nil {
		t.Fatalf("update file name: %v", err)
	}
	validatedAt := time.Date(2026, 8, 4, 12, 0, 0, 0, time.UTC)
	if err := repository.UpdateValidation(ctx, file.ID, application.ValidationUpdate{ContentType: "application/pdf", DetectedContentType: "application/pdf", ContentSHA256: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", Status: domain.ValidationStatusValidated, PolicyVersion: files.FileUploadPolicyVersion, ValidatedAt: &validatedAt}); err != nil {
		t.Fatalf("update validation: %v", err)
	}
	candidates, err := repository.FindRotationCandidates(ctx, time.Date(2026, 7, 1, 0, 0, 0, 0, time.UTC), "files", 10)
	if err != nil || len(candidates) != 1 {
		t.Fatalf("rotation candidates = %#v err=%v", candidates, err)
	}
	if err := repository.UpdateBucket(ctx, file.ID, "files-archive"); err != nil {
		t.Fatalf("update bucket: %v", err)
	}
	loaded, err = repository.FindByID(ctx, file.ID)
	if err != nil || loaded.Name != "renamed.pdf" || loaded.Bucket != "files-archive" || loaded.ValidationStatus != domain.ValidationStatusValidated || loaded.ContentSHA256 == "" {
		t.Fatalf("updated file = %#v err=%v", loaded, err)
	}
	if err := repository.Delete(ctx, file.ID); err != nil {
		t.Fatalf("delete file: %v", err)
	}
	if _, err := repository.FindByID(ctx, file.ID); !errors.Is(err, application.ErrFileNotFound) {
		t.Fatalf("find deleted error = %v", err)
	}
}

func TestRepositoryExcludesMessageImagesFromOrdinaryFileList(t *testing.T) {
	db := testutil.OpenIsolatedSQLite(t)
	if err := db.AutoMigrate(files.Models()...); err != nil {
		t.Fatalf("migrate Files models: %v", err)
	}
	repository := gormadapter.NewRepository(db)
	images := gormadapter.NewMessageImageStore(db)
	managed := domain.File{Name: "report.pdf", Bucket: "files", ObjectName: "report.pdf", ContentType: "application/pdf", Purpose: string(uploadsecurity.PurposeManagedFile), ValidationStatus: domain.ValidationStatusValidated}
	if err := repository.Create(context.Background(), &managed); err != nil {
		t.Fatalf("create managed file: %v", err)
	}
	image := domain.File{Name: "notice.png", Bucket: "files", ObjectName: "message-images/notice.png", ContentType: "image/png", Purpose: string(uploadsecurity.PurposeMessageImage), ValidationStatus: domain.ValidationStatusValidated}
	if err := images.CreateMessageImage(context.Background(), &image); err != nil {
		t.Fatalf("create message image: %v", err)
	}
	list, total, err := repository.List(context.Background(), 1, 10, "")
	if err != nil || total != 1 || len(list) != 1 || list[0].ID != managed.ID {
		t.Fatalf("ordinary file list = %#v total=%d err=%v", list, total, err)
	}
}
func TestRepositoryHidesMessageImagesFromOrdinaryFindByID(t *testing.T) {
	db := testutil.OpenIsolatedSQLite(t)
	if err := db.AutoMigrate(files.Models()...); err != nil {
		t.Fatalf("migrate Files models: %v", err)
	}
	repository := gormadapter.NewRepository(db)
	images := gormadapter.NewMessageImageStore(db)
	image := domain.File{Name: "notice.png", Bucket: "files", ObjectName: "message-images/notice.png", ContentType: "image/png", Purpose: string(uploadsecurity.PurposeMessageImage), ValidationStatus: domain.ValidationStatusValidated}
	if err := images.CreateMessageImage(context.Background(), &image); err != nil {
		t.Fatalf("create message image: %v", err)
	}
	if _, err := repository.FindByID(context.Background(), image.ID); !errors.Is(err, application.ErrFileNotFound) {
		t.Fatalf("ordinary find error = %v, want ErrFileNotFound", err)
	}
}

func TestRepositoryListsBoundValidatedMessageImageIDsInAscendingOrder(t *testing.T) {
	db := testutil.OpenIsolatedSQLite(t)
	if err := db.AutoMigrate(files.Models()...); err != nil {
		t.Fatalf("migrate Files models: %v", err)
	}
	repository := gormadapter.NewMessageImageStore(db)
	ctx := context.Background()

	empty, err := repository.ListBoundMessageImageIDs(ctx, []string{"", ""})
	if err != nil || len(empty) != 0 {
		t.Fatalf("empty ListBoundMessageImageIDs = %#v err=%v", empty, err)
	}

	validA1 := domain.File{Name: "a1.jpg", Bucket: "files", ObjectName: "message-images/a1.jpg", ContentType: "image/jpeg", Purpose: string(uploadsecurity.PurposeMessageImage), LogicalMessageID: "logical-a", ValidationStatus: domain.ValidationStatusValidated}
	validA2 := domain.File{Name: "a2.png", Bucket: "files", ObjectName: "message-images/a2.png", ContentType: "image/png", Purpose: string(uploadsecurity.PurposeMessageImage), LogicalMessageID: "logical-a", ValidationStatus: domain.ValidationStatusValidated}
	validB1 := domain.File{Name: "b1.webp", Bucket: "files", ObjectName: "message-images/b1.webp", ContentType: "image/webp", Purpose: string(uploadsecurity.PurposeMessageImage), LogicalMessageID: "logical-b", ValidationStatus: domain.ValidationStatusValidated}
	unvalidated := domain.File{Name: "unv.png", Bucket: "files", ObjectName: "message-images/unv.png", ContentType: "image/png", Purpose: string(uploadsecurity.PurposeMessageImage), LogicalMessageID: "logical-a", ValidationStatus: domain.ValidationStatusLegacyUnverified}
	nonImage := domain.File{Name: "doc.pdf", Bucket: "files", ObjectName: "message-images/doc.pdf", ContentType: "application/pdf", Purpose: string(uploadsecurity.PurposeMessageImage), LogicalMessageID: "logical-a", ValidationStatus: domain.ValidationStatusValidated}
	managed := domain.File{Name: "m.png", Bucket: "files", ObjectName: "m.png", ContentType: "image/png", Purpose: string(uploadsecurity.PurposeManagedFile), LogicalMessageID: "logical-a", ValidationStatus: domain.ValidationStatusValidated}
	queued := domain.File{Name: "q.png", Bucket: "files", ObjectName: "message-images/q.png", ContentType: "image/png", Purpose: string(uploadsecurity.PurposeMessageImage), LogicalMessageID: "logical-a", ValidationStatus: domain.ValidationStatusValidated}
	unbound := domain.File{Name: "u.png", Bucket: "files", ObjectName: "message-images/u.png", ContentType: "image/png", Purpose: string(uploadsecurity.PurposeMessageImage), LogicalMessageID: "", ValidationStatus: domain.ValidationStatusValidated}
	for _, file := range []*domain.File{&validA1, &validA2, &validB1, &unvalidated, &nonImage, &managed, &queued, &unbound} {
		if err := repository.CreateMessageImage(ctx, file); err != nil {
			t.Fatalf("create file %s: %v", file.Name, err)
		}
	}
	if err := db.Create(&files.MessageImageCleanupJob{FileID: queued.ID, Bucket: queued.Bucket, ObjectName: queued.ObjectName, ObjectKeyHash: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", Status: "pending"}).Error; err != nil {
		t.Fatalf("create cleanup job: %v", err)
	}

	got, err := repository.ListBoundMessageImageIDs(ctx, []string{"logical-a", "logical-b", "logical-a", "", "logical-missing"})
	if err != nil {
		t.Fatalf("ListBoundMessageImageIDs() err = %v", err)
	}
	want := map[string][]uint{
		"logical-a": {validA1.ID, validA2.ID},
		"logical-b": {validB1.ID},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("ListBoundMessageImageIDs() = %#v, want %#v", got, want)
	}
}
