package consumer

import (
	"context"
	"encoding/json"
	"log"
	"redbook/internal/pkg/cache"
	iredis "redbook/internal/pkg/redis"
	"redbook/internal/user"

	"github.com/apache/rocketmq-client-go/v2"
	"github.com/apache/rocketmq-client-go/v2/consumer"
	"github.com/apache/rocketmq-client-go/v2/primitive"
	"github.com/apache/rocketmq-client-go/v2/rlog"
	goredis "github.com/redis/go-redis/v9"
	"gorm.io/gorm"
)

type TimePushConsumer struct {
	db       *gorm.DB
	consumer rocketmq.PushConsumer
	user.UserService
}

func NewTimePushConsumer(db *gorm.DB, nameServer string) (*TimePushConsumer, error) {
	tc := &TimePushConsumer{db: db}

	// 关闭 RocketMQ 客户端的 info 级别日志（避免每秒刷 offset 提交日志）
	rlog.SetLogLevel("warn")

	c, err := rocketmq.NewPushConsumer(
		consumer.WithNameServer([]string{nameServer}),
		consumer.WithGroupName("redbook-timepush-consumer"),
		consumer.WithConsumeGoroutineNums(1),
	)
	if err != nil {
		return nil, err
	}

	if err := c.Subscribe("time_push", consumer.MessageSelector{}, tc.handle); err != nil {
		return nil, err
	}

	if err := c.Start(); err != nil {
		return nil, err
	}

	tc.consumer = c
	log.Println("[timepush-Consumer] started, listening on time_push")
	return tc, nil
}

// handle 处理单条发布消息。
func (tc *TimePushConsumer) handle(ctx context.Context, msgs ...*primitive.MessageExt) (consumer.ConsumeResult, error) {
	for _, msg := range msgs {
		if err := tc.process(ctx, msg); err != nil {
			log.Printf("[timpush-Consumer] process error: err=%v", err)
			return consumer.ConsumeRetryLater, nil
		}
	}
	return consumer.ConsumeSuccess, nil
}
func (tc *TimePushConsumer) process(ctx context.Context, msg *primitive.MessageExt) error {
	var timeItem TimePush
	if err := json.Unmarshal(msg.Body, &timeItem); err != nil {
		log.Printf("[TimePush-Consumer] unmarshal error: %v", err)
		return nil // 解析失败不重试，丢弃消息
	}
	pipe := iredis.Client.Pipeline()
	// 遍历fans列表，建立pipe管道逐个推送
	for idx, userId := range timeItem.Fans {
		pipe.ZAdd(ctx, cache.FeedTimePushUserInbox(userId), goredis.Z{
			Member: timeItem.UserId,
			Score:  float64(timeItem.CreateTime.Unix()),
		})
		timeItem.LastFanId = userId
		// 每当写入100个都更新一次数据库保存当前推流进度
		if idx%100 == 0 {
			tc.db.WithContext(ctx).Create(timeItem)
		}
	}
	return nil
}
