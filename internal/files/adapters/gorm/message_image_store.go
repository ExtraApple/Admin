package gormadapter

import (
	"context"
	"errors"
	"slices"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"admin/internal/files"
	"admin/internal/files/application"
	"admin/internal/files/domain"
	platformdatabase "admin/internal/platform/database"
)

type MessageImageStore struct{ db *gorm.DB }

func NewMessageImageStore(db *gorm.DB) *MessageImageStore { return &MessageImageStore{db: db} }

func (s *MessageImageStore) connection(ctx context.Context) *gorm.DB {
	return platformdatabase.FromContext(ctx, s.db)
}

func (s *MessageImageStore) CreateMessageImage(ctx context.Context, file *domain.File) error {
	record := fromDomain(*file)
	if err := s.connection(ctx).Create(&record).Error; err != nil {
		return err
	}
	*file = toDomain(record)
	return nil
}

func (s *MessageImageStore) FindMessageImage(ctx context.Context, id uint) (domain.File, error) {
	var record files.File
	if err := s.connection(ctx).Where("purpose = ?", "message_image").Where("NOT EXISTS (SELECT 1 FROM message_image_cleanup_jobs AS job WHERE job.file_id = files.id)").First(&record, id).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return domain.File{}, application.ErrFileNotFound
		}
		return domain.File{}, err
	}
	return toDomain(record), nil
}

func (s *MessageImageStore) ListBoundMessageImageIDs(ctx context.Context, logicalMessageIDs []string) (map[string][]uint, error) {
	uniqueIDs := make([]string, 0, len(logicalMessageIDs))
	seen := make(map[string]struct{}, len(logicalMessageIDs))
	for _, id := range logicalMessageIDs {
		if id == "" {
			continue
		}
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		uniqueIDs = append(uniqueIDs, id)
	}
	result := make(map[string][]uint, len(uniqueIDs))
	if len(uniqueIDs) == 0 {
		return result, nil
	}
	var records []files.File
	if err := s.connection(ctx).Model(&files.File{}).
		Select("id, logical_message_id").
		Where("purpose = ?", "message_image").
		Where("logical_message_id IN ?", uniqueIDs).
		Where("validation_status = ?", domain.ValidationStatusValidated).
		Where("content_type IN ?", []string{"image/jpeg", "image/png", "image/webp"}).
		Where("NOT EXISTS (SELECT 1 FROM message_image_cleanup_jobs AS job WHERE job.file_id = files.id)").
		Order("id asc").
		Find(&records).Error; err != nil {
		return nil, err
	}
	for _, record := range records {
		if record.ID == 0 || record.LogicalMessageID == "" {
			continue
		}
		result[record.LogicalMessageID] = append(result[record.LogicalMessageID], record.ID)
	}
	return result, nil
}

func (s *MessageImageStore) BindMessageImages(ctx context.Context, request application.MessageImageBindRequest) error {
	if request.ActorID == 0 || request.MessageLogicalID == "" || len(request.ImageIDs) == 0 {
		return application.ErrStateConflict
	}
	ids := make([]uint, 0, len(request.ImageIDs))
	seen := make(map[uint]struct{}, len(request.ImageIDs))
	for _, id := range request.ImageIDs {
		if id == 0 {
			return application.ErrStateConflict
		}
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		ids = append(ids, id)
	}
	slices.Sort(ids)
	return platformdatabase.NewTransactionRunner(s.db).Run(ctx, func(tx context.Context) error {
		db := s.connection(tx)
		for _, id := range ids {
			var file files.File
			if err := db.Clauses(clause.Locking{Strength: "UPDATE"}).First(&file, id).Error; err != nil {
				if errors.Is(err, gorm.ErrRecordNotFound) {
					return application.ErrFileNotFound
				}
				return err
			}
			now := db.NowFunc().UTC()
			if file.Purpose != "message_image" || file.UploaderID != request.ActorID || file.LogicalMessageID != "" || file.BindingExpiresAt == nil || !now.Before(*file.BindingExpiresAt) {
				return application.ErrStateConflict
			}
			var job files.MessageImageCleanupJob
			err := db.Clauses(clause.Locking{Strength: "UPDATE"}).Where("file_id = ?", id).First(&job).Error
			if err == nil {
				return application.ErrStateConflict
			}
			if !errors.Is(err, gorm.ErrRecordNotFound) {
				return err
			}
		}
		result := db.Model(&files.File{}).Where("id IN ?", ids).Update("logical_message_id", request.MessageLogicalID)
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected != int64(len(ids)) {
			return application.ErrStateConflict
		}
		return nil
	})
}

var _ application.MessageImageRepository = (*MessageImageStore)(nil)
