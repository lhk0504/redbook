package note

import (
	"context"

	"redbook/internal/mq"
	"redbook/internal/topic"

	"gorm.io/gorm"
)

type NoteRepository struct {
	db *gorm.DB
}

func NewNoteRepository(db *gorm.DB) *NoteRepository {
	return &NoteRepository{db: db}
}

// CreateNote 插入一条笔记记录。
func (r *NoteRepository) CreateNote(ctx context.Context, note *Note) error {
	return r.db.WithContext(ctx).Create(note).Error
}

// CreateNoteCount 初始化笔记计数记录（所有计数为 0）。
func (r *NoteRepository) CreateNoteCount(ctx context.Context, noteID int64) error {
	return r.db.WithContext(ctx).Create(&NoteCount{NoteID: noteID}).Error
}

// CreateNoteTopics 批量插入笔记-话题关联记录。
func (r *NoteRepository) CreateNoteTopics(ctx context.Context, records []topic.NoteTopic) error {
	if len(records) == 0 {
		return nil
	}
	return r.db.WithContext(ctx).Create(&records).Error
}

// CheckTopicsExist 校验给定的话题 ID 是否全部存在。
// 返回存在的 ID 集合，调用方比对缺失项。
func (r *NoteRepository) CheckTopicsExist(ctx context.Context, topicIDs []int64) (map[int64]bool, error) {
	if len(topicIDs) == 0 {
		return nil, nil
	}
	var existIDs []int64
	err := r.db.WithContext(ctx).
		Model(&topic.Topic{}).
		Where("id IN ?", topicIDs).
		Pluck("id", &existIDs).Error
	if err != nil {
		return nil, err
	}
	m := make(map[int64]bool, len(existIDs))
	for _, id := range existIDs {
		m[id] = true
	}
	return m, nil
}

// CreateLocalMessage 插入本地消息表记录。
func (r *NoteRepository) CreateLocalMessage(ctx context.Context, msg *mq.LocalMessage) error {
	return r.db.WithContext(ctx).Create(msg).Error
}

// UpdateNoteStatus 更新笔记状态（用于草稿转发布）。
func (r *NoteRepository) UpdateNoteStatus(ctx context.Context, noteID int64, userID int64, fromStatus, toStatus int8) error {
	result := r.db.WithContext(ctx).
		Model(&Note{}).
		Where("id = ? AND user_id = ? AND status = ?", noteID, userID, fromStatus).
		Update("status", toStatus)
	if result.RowsAffected == 0 {
		return gorm.ErrRecordNotFound
	}
	return result.Error
}
