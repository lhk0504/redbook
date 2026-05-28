// Package consumer MQ 消费者模块。
package consumer

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"math/rand"
	"time"

	"redbook/internal/note"
	"redbook/internal/pkg/redis"

	"github.com/apache/rocketmq-client-go/v2"
	"github.com/apache/rocketmq-client-go/v2/consumer"
	"github.com/apache/rocketmq-client-go/v2/primitive"
	"gorm.io/gorm"
)

// AuditConsumer 笔记审核消费者。
// 监听 note_publish topic，将笔记状态从 1（审核中）改为 2（已发布），
// 审核通过后将笔记信息写入 Redis 缓存预热。
//
// 当前版本：收到消息后直接通过审核（不做敏感词/图片检测）。
// 后期接入审核服务后，在 handle 中添加判断逻辑。
type AuditConsumer struct {
	db       *gorm.DB
	consumer rocketmq.PushConsumer
}

// NewAuditConsumer 创建并启动审核消费者。
func NewAuditConsumer(db *gorm.DB, nameServer string) (*AuditConsumer, error) {
	ac := &AuditConsumer{db: db}

	c, err := rocketmq.NewPushConsumer(
		consumer.WithNameServer([]string{nameServer}),
		consumer.WithGroupName("redbook-audit-consumer"),
		consumer.WithConsumeGoroutineNums(1),
	)
	if err != nil {
		return nil, err
	}

	if err := c.Subscribe("note_publish", consumer.MessageSelector{}, ac.handle); err != nil {
		return nil, err
	}

	if err := c.Start(); err != nil {
		return nil, err
	}

	ac.consumer = c
	log.Println("[Audit-Consumer] started, listening on note_publish")
	return ac, nil
}

// handle 处理单条审核消息。
func (ac *AuditConsumer) handle(ctx context.Context, msgs ...*primitive.MessageExt) (consumer.ConsumeResult, error) {
	for _, msg := range msgs {
		if err := ac.process(ctx, msg); err != nil {
			log.Printf("[Audit-Consumer] process error: err=%v", err)
			return consumer.ConsumeRetryLater, nil
		}
	}
	return consumer.ConsumeSuccess, nil
}

// process 解析消息、审核通过、缓存预热。
func (ac *AuditConsumer) process(ctx context.Context, msg *primitive.MessageExt) error {
	var payload struct {
		NoteID int64 `json:"note_id"`
		UserID int64 `json:"user_id"`
	}
	if err := json.Unmarshal(msg.Body, &payload); err != nil {
		log.Printf("[Audit-Consumer] unmarshal error: %v", err)
		return nil // 解析失败不重试，丢弃消息
	}

	// 1. 审核通过：status 1(审核中) → 2(已发布)
	result := ac.db.Model(&note.Note{}).
		Where("id = ? AND status = ?", payload.NoteID, note.StatusAuditing).
		Update("status", note.StatusPublished)
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected == 0 {
		log.Printf("[Audit-Consumer] note %d not found or already published, skip", payload.NoteID)
		return nil
	}

	// 2. 查询完整的笔记信息（用于缓存预热）
	var n note.Note
	if err := ac.db.First(&n, payload.NoteID).Error; err != nil {
		log.Printf("[Audit-Consumer] query note error: id=%d err=%v", payload.NoteID, err)
		return nil // 查询失败不重试
	}

	// 3. 查询笔记计数
	var nc note.NoteCount
	ac.db.First(&nc, payload.NoteID)

	// 4. 写入 Redis 缓存预热（note:{user_id}:{note_id} Hash）
	// TTL = 12h + 随机 0~30min，防止缓存雪崩
	noteKey := fmt.Sprintf("note:%d:%d", payload.UserID, payload.NoteID)
	ttl := 12*time.Hour + time.Duration(rand.Intn(30))*time.Minute
	pipe := redis.Client.Pipeline()

	pipe.HSet(ctx, noteKey, map[string]interface{}{
		"id":            n.ID,
		"user_id":       n.UserID,
		"title":         n.Title,
		"content":       n.Content,
		"images":        string(mustMarshal(n.Images)),
		"tags":          string(mustMarshal(n.Tags)),
		"type":          n.Type,
		"status":        n.Status,
		"visibility":    n.Visibility,
		"city":          n.City,
		"created_at":    n.CreatedAt.Format(time.RFC3339),
		"like_count":    nc.LikeCount,
		"collect_count": nc.CollectCount,
		"comment_count": nc.CommentCount,
		"view_count":    nc.ViewCount,
	})
	pipe.Expire(ctx, noteKey, ttl)

	if _, err := pipe.Exec(ctx); err != nil {
		log.Printf("[Audit-Consumer] cache warm error: id=%d err=%v", payload.NoteID, err)
		// 缓存写入失败不影响业务，只记日志
	}

	log.Printf("[Audit-Consumer] note %d audit passed + cached", payload.NoteID)
	return nil
}

// Shutdown 优雅关闭消费者。
func (ac *AuditConsumer) Shutdown() error {
	if ac.consumer != nil {
		return ac.consumer.Shutdown()
	}
	return nil
}

// mustMarshal 序列化 JSON，失败时返回空数组。
func mustMarshal(v interface{}) []byte {
	data, err := json.Marshal(v)
	if err != nil {
		return []byte("[]")
	}
	return data
}
