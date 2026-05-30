package consumer

import (
	"context"
	"encoding/json"
	"log"

	"redbook/internal/interaction"
	"redbook/internal/pkg/snowflake"

	"github.com/apache/rocketmq-client-go/v2"
	"github.com/apache/rocketmq-client-go/v2/consumer"
	"github.com/apache/rocketmq-client-go/v2/primitive"
	"github.com/apache/rocketmq-client-go/v2/rlog"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// LikeConsumer 点赞/取消点赞消费者。
// 监听 redbook-interaction_like topic，将点赞记录写入/逻辑删除 t_like 表。
type LikeConsumer struct {
	db       *gorm.DB
	consumer rocketmq.PushConsumer
}

func NewLikeConsumer(db *gorm.DB, nameServer string) (*LikeConsumer, error) {
	lc := &LikeConsumer{db: db}

	rlog.SetLogLevel("warn")

	c, err := rocketmq.NewPushConsumer(
		consumer.WithNameServer([]string{nameServer}),
		consumer.WithGroupName("redbook-like-consumer"),
		consumer.WithConsumeGoroutineNums(1),
	)
	if err != nil {
		return nil, err
	}

	if err := c.Subscribe("redbook-interaction_like", consumer.MessageSelector{}, lc.handle); err != nil {
		return nil, err
	}

	if err := c.Start(); err != nil {
		return nil, err
	}

	lc.consumer = c
	log.Println("[Like-Consumer] started, listening on redbook-interaction_like")
	return lc, nil
}

func (lc *LikeConsumer) handle(ctx context.Context, msgs ...*primitive.MessageExt) (consumer.ConsumeResult, error) {
	for _, msg := range msgs {
		if err := lc.process(ctx, msg); err != nil {
			log.Printf("[Like-Consumer] process error: err=%v", err)
			return consumer.ConsumeRetryLater, nil
		}
	}
	return consumer.ConsumeSuccess, nil
}

func (lc *LikeConsumer) process(ctx context.Context, msg *primitive.MessageExt) error {
	var payload struct {
		Action string `json:"action"` // "like:add" 或 "like:remove"
		UserID int64  `json:"user_id"`
		NoteID int64  `json:"note_id"`
	}
	if err := json.Unmarshal(msg.Body, &payload); err != nil {
		log.Printf("[Like-Consumer] unmarshal error: %v", err)
		return nil
	}

	switch payload.Action {
	case "like:add":
		// INSERT IGNORE（幂等，唯一索引兜底）
		like := &interaction.Like{
			ID:     snowflake.GenID(),
			UserID: payload.UserID,
			NoteID: payload.NoteID,
		}
		// TODO 用户总赞数加一，帖子计数加一，点赞请求是非常高频的请求，应该定时同步到数据库，减少数据库压力
		return lc.db.WithContext(ctx).
			Clauses(clause.OnConflict{DoNothing: true}).
			Create(like).Error

	case "like:remove":
		// TODO 用户总赞数减一，帖子计数减一
		// 逻辑删除：设置 is_deleted=1
		return lc.db.WithContext(ctx).
			Model(&interaction.Like{}).
			Where("user_id = ? AND note_id = ? AND is_deleted = 0", payload.UserID, payload.NoteID).
			Update("is_deleted", 1).Error

	default:
		log.Printf("[Like-Consumer] unknown action: %s", payload.Action)
		return nil
	}
}

func (lc *LikeConsumer) Shutdown() error {
	if lc.consumer != nil {
		return lc.consumer.Shutdown()
	}
	return nil
}
