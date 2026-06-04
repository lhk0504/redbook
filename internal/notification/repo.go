package notification

import (
	"context"

	"gorm.io/gorm"
)

type NotificationRepository struct {
	db *gorm.DB
}

func NewNotificationRepository(db *gorm.DB) *NotificationRepository {
	return &NotificationRepository{db: db}
}

// Create 插入通知记录。
func (r *NotificationRepository) Create(ctx context.Context, n *Notification) error {
	return r.db.WithContext(ctx).Create(n).Error
}

// List 查询通知列表（游标分页）。
func (r *NotificationRepository) List(ctx context.Context, userID int64, cursor int64, limit int) ([]Notification, error) {
	var notifications []Notification
	q := r.db.WithContext(ctx).
		Where("user_id = ?", userID).
		Order("id DESC").
		Limit(limit + 1)

	if cursor > 0 {
		q = q.Where("id < ?", cursor)
	}

	if err := q.Find(&notifications).Error; err != nil {
		return nil, err
	}
	return notifications, nil
}
