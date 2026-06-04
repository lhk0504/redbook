package consumer

import (
	"context"
	"encoding/json"
	"fmt"
	"log"

	"redbook/internal/notification"
	"redbook/internal/pkg/cache"
	iredis "redbook/internal/pkg/redis"

	"github.com/apache/rocketmq-client-go/v2"
	"github.com/apache/rocketmq-client-go/v2/consumer"
	"github.com/apache/rocketmq-client-go/v2/primitive"
	"github.com/apache/rocketmq-client-go/v2/rlog"
)

// NotificationConsumer 通知消费者。
// 监听多个 topic（点赞、关注），生成通知写入 DB + 推送 SSE。
type NotificationConsumer struct {
	consumer rocketmq.PushConsumer
	service  *notification.NotificationService
}

func NewNotificationConsumer(nameServer string, service *notification.NotificationService) (*NotificationConsumer, error) {
	nc := &NotificationConsumer{service: service}
	rlog.SetLogLevel("warn")
	c, err := rocketmq.NewPushConsumer(
		consumer.WithNameServer([]string{nameServer}),
		consumer.WithGroupName("redbook-notification-consumer"),
		consumer.WithConsumeGoroutineNums(1),
	)
	if err != nil {
		return nil, err
	}
	// 订阅点赞 topic
	if err := c.Subscribe("redbook-interaction_like", consumer.MessageSelector{}, nc.handleLike); err != nil {
		return nil, err
	}
	// 订阅关注 topic
	if err := c.Subscribe("redbook-social_follow", consumer.MessageSelector{}, nc.handleFollow); err != nil {
		return nil, err
	}
	if err := c.Start(); err != nil {
		return nil, err
	}

	nc.consumer = c
	log.Println("[Notification-Consumer] started")
	return nc, nil
}
func (nc *NotificationConsumer) handleLike(ctx context.Context, msgs ...*primitive.MessageExt) (consumer.ConsumeResult, error) {
	for _, msg := range msgs {
		var payload struct {
			Action string `json:"action"`
			UserID int64  `json:"user_id"`
			NoteID int64  `json:"note_id"`
		}
		if err := json.Unmarshal(msg.Body, &payload); err != nil {
			continue
		}
		if payload.Action == "like:add" {
			// 查询笔记作者 ID
			authorID := getNoteAuthorID(ctx, payload.NoteID)
			if authorID == 0 || authorID == payload.UserID {
				continue // 作者不存在或自己给自己点赞，跳过
			}
			nc.service.Notify(ctx, authorID, payload.UserID, 1, payload.NoteID,
				fmt.Sprintf("赞了你的笔记"))
		}
	}
	return consumer.ConsumeSuccess, nil
}

// getNoteAuthorID 从笔记缓存获取作者 ID。
func getNoteAuthorID(ctx context.Context, noteID int64) int64 {
	noteKey := cache.NoteKey(noteID)
	uidStr, err := iredis.Client.HGet(ctx, noteKey, "user_id").Result()

	if err != nil {
		return 0
	}
	var uid int64
	fmt.Sscanf(uidStr, "%d", &uid)
	return uid
}
func (nc *NotificationConsumer) handleFollow(ctx context.Context, msgs ...*primitive.MessageExt) (consumer.ConsumeResult, error) {
	for _, msg := range msgs {
		var payload struct {
			Action   string `json:"action"`
			UserID   int64  `json:"user_id"`
			TargetID int64  `json:"target_id"`
		}
		if err := json.Unmarshal(msg.Body, &payload); err != nil {
			continue
		}

		if payload.Action == "follow:add" {
			nc.service.Notify(ctx, payload.TargetID, payload.UserID, 3, 0,
				fmt.Sprintf("关注了你"))
		}
	}
	return consumer.ConsumeSuccess, nil
}
func (nc *NotificationConsumer) Shutdown() error {
	if nc.consumer != nil {
		return nc.consumer.Shutdown()
	}
	return nil
}
