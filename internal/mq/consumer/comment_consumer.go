package consumer

import (
	"context"
	"encoding/json"
	"log"

	"redbook/internal/pkg/cache"
	iredis "redbook/internal/pkg/redis"

	"github.com/apache/rocketmq-client-go/v2"
	"github.com/apache/rocketmq-client-go/v2/consumer"
	"github.com/apache/rocketmq-client-go/v2/primitive"
	"github.com/apache/rocketmq-client-go/v2/rlog"
)

type CommentConsumer struct {
	consumer rocketmq.PushConsumer
}

func NewCommentConsumer(nameServer string) (*CommentConsumer, error) {
	cc := &CommentConsumer{}
	rlog.SetLogLevel("warn")

	c, err := rocketmq.NewPushConsumer(
		consumer.WithNameServer([]string{nameServer}),
		consumer.WithGroupName("redbook-comment-consumer"),
		consumer.WithConsumeGoroutineNums(1),
	)
	if err != nil {
		return nil, err
	}
	if err := c.Subscribe("redbook-interaction_comment", consumer.MessageSelector{}, cc.handle); err != nil {
		return nil, err
	}
	if err := c.Start(); err != nil {
		return nil, err
	}
	cc.consumer = c
	log.Println("[Comment-Consumer] started, listening on redbook-interaction_comment")
	return cc, nil
}

func (cc *CommentConsumer) handle(ctx context.Context, msgs ...*primitive.MessageExt) (consumer.ConsumeResult, error) {
	for _, msg := range msgs {
		if err := cc.process(ctx, msg); err != nil {
			log.Printf("[Comment-Consumer] process error: %v", err)
			return consumer.ConsumeRetryLater, nil
		}
	}
	return consumer.ConsumeSuccess, nil
}

func (cc *CommentConsumer) process(ctx context.Context, msg *primitive.MessageExt) error {
	var payload struct {
		Action    string `json:"action"`
		CommentID string `json:"comment_id"`
		NoteID    int64  `json:"note_id"`
		UserID    int64  `json:"user_id"`
		ReplyUID  int64  `json:"reply_uid"`
	}
	if err := json.Unmarshal(msg.Body, &payload); err != nil {
		return nil
	}

	noteCountKey := cache.NoteKey(payload.NoteID)

	switch payload.Action {
	case "comment:add":
		iredis.Client.HIncrBy(ctx, noteCountKey, "comment_count", 1)
		if payload.ReplyUID > 0 && payload.ReplyUID != payload.UserID {
			log.Printf("[Comment-Consumer] reply notification: user %d → user %d", payload.UserID, payload.ReplyUID)
		}
	case "comment:remove":
		iredis.Client.HIncrBy(ctx, noteCountKey, "comment_count", -1)
	}
	return nil
}

func (cc *CommentConsumer) Shutdown() error {
	if cc.consumer != nil {
		return cc.consumer.Shutdown()
	}
	return nil
}
