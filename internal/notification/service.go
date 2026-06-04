package notification

import (
	"context"
	"log"
	"redbook/internal/pkg/cache"
	iredis "redbook/internal/pkg/redis"
	"redbook/internal/pkg/snowflake"
	"strconv"
	"time"

	"github.com/gin-gonic/gin"
)

type NotificationService struct {
	repo *NotificationRepository
	sse  *SSEManager
}

func NewNotificationService(repo *NotificationRepository, sse *SSEManager) *NotificationService {
	return &NotificationService{repo: repo, sse: sse}
}
func (s *NotificationService) Notify(ctx context.Context, userID, senderID int64, nType int8, targetID int64, content string) {
	n := &Notification{
		ID:       snowflake.GenID(),
		UserID:   userID,
		SenderID: senderID,
		Type:     nType,
		TargetID: targetID,
		Content:  content,
	}
	// 1. 写 DB
	if err := s.repo.Create(ctx, n); err != nil {
		log.Printf("[Notification] write db error: %v", err)
		return
	}
	// 2. Redis 计数 +1
	field := unreadField(nType)
	iredis.Client.HIncrBy(ctx, cache.UserUnreadKey(userID), field, 1)
	// 3. SSE 推送（在线用户）
	s.sse.Send(userID, &NotificationResponse{
		ID:        n.ID,
		SenderID:  n.SenderID,
		Type:      n.Type,
		TargetID:  n.TargetID,
		Content:   n.Content,
		CreatedAt: n.CreatedAt.Format(time.RFC3339),
	})
}

// GetNotifications 获取通知列表。
func (s *NotificationService) GetNotifications(ctx *gin.Context, userID int64, cursor int64, limit int) ([]*NotificationResponse, int64, bool, error) {
	notifications, err := s.repo.List(ctx, userID, cursor, limit)
	if err != nil {
		return nil, 0, false, err
	}
	hasMore := len(notifications) > limit
	if hasMore {
		notifications = notifications[:limit]
	}
	results := make([]*NotificationResponse, 0, len(notifications))
	for _, n := range notifications {
		results = append(results, &NotificationResponse{
			ID:        n.ID,
			SenderID:  n.SenderID,
			Type:      n.Type,
			TargetID:  n.TargetID,
			Content:   n.Content,
			CreatedAt: n.CreatedAt.Format(time.RFC3339),
		})
	}
	var nextCursor int64
	if len(notifications) > 0 {
		nextCursor = notifications[len(notifications)-1].ID
	}
	return results, nextCursor, hasMore, nil
}

// GetUnread 获取未读计数。
func (s *NotificationService) GetUnread(ctx context.Context, userID int64) (*UnreadResponse, error) {
	key := cache.UserUnreadKey(userID)
	vals, err := iredis.Client.HGetAll(ctx, key).Result()
	if err != nil {
		return nil, err
	}

	return &UnreadResponse{
		Like:    parseInt64(vals["like"]),
		Follow:  parseInt64(vals["follow"]),
		Comment: parseInt64(vals["comment"]),
	}, nil
}
func parseInt64(s string) int64 {
	n, _ := strconv.ParseInt(s, 10, 64)
	return n
}
func unreadField(nType int8) string {
	switch nType {
	case 1:
		return "like"
	case 2:
		return "comment"
	case 3:
		return "follow"
	default:
		return "like"
	}
}

// MarkAllRead 标记全部已读（计数归零）。
func (s *NotificationService) MarkAllRead(ctx context.Context, userID int64) error {
	key := cache.UserUnreadKey(userID)
	return iredis.Client.HSet(ctx, key, map[string]interface{}{
		"like":    0,
		"follow":  0,
		"comment": 0,
	}).Err()
}
