package consumer

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"redbook/internal/mq/producer"
	"redbook/internal/pkg/cache"
	iredis "redbook/internal/pkg/redis"
	"redbook/internal/user"
	"strconv"
	"time"

	"github.com/apache/rocketmq-client-go/v2"
	"github.com/apache/rocketmq-client-go/v2/consumer"
	"github.com/apache/rocketmq-client-go/v2/primitive"
	"github.com/apache/rocketmq-client-go/v2/rlog"
	"gorm.io/gorm"
)

// timeline Consumer 订阅笔记发布事件
type TimeLineConsumer struct {
	db       *gorm.DB
	consumer rocketmq.PushConsumer
	user.UserService
	prod producer.Producer
}

func NewTimeLineConsumer(db *gorm.DB, nameServer string) (*TimeLineConsumer, error) {
	tc := &TimeLineConsumer{db: db}

	// 关闭 RocketMQ 客户端的 info 级别日志（避免每秒刷 offset 提交日志）
	rlog.SetLogLevel("warn")

	c, err := rocketmq.NewPushConsumer(
		consumer.WithNameServer([]string{nameServer}),
		consumer.WithGroupName("redbook-timeline-consumer"),
		consumer.WithConsumeGoroutineNums(1),
	)
	if err != nil {
		return nil, err
	}

	if err := c.Subscribe("note_publish", consumer.MessageSelector{}, tc.handle); err != nil {
		return nil, err
	}

	if err := c.Start(); err != nil {
		return nil, err
	}

	tc.consumer = c
	log.Println("[timeline-Consumer] started, listening on note_publish")
	return tc, nil
}

// handle 处理单条发布消息。
func (tc *TimeLineConsumer) handle(ctx context.Context, msgs ...*primitive.MessageExt) (consumer.ConsumeResult, error) {
	for _, msg := range msgs {
		if err := tc.process(ctx, msg); err != nil {
			log.Printf("[timeline-Consumer] process error: err=%v", err)
			return consumer.ConsumeRetryLater, nil
		}
	}
	return consumer.ConsumeSuccess, nil
}

func (tc *TimeLineConsumer) process(ctx context.Context, msg *primitive.MessageExt) error {
	// timeline 推送业务采用推拉结合的方式进行，推送策略为，若发布者粉丝数少于1000，则进行推方式，或发布者粉丝数大于1000，优先推送给最近两天登录的用户。其他用户采取拉模式的方式
	// 1.获取发布者用户信息，得到分数数目
	var payload struct {
		NoteID     int64     `json:"note_id"`
		UserID     int64     `json:"user_id"`
		CreateTime time.Time `json:"create_time"`
	}
	if err := json.Unmarshal(msg.Body, &payload); err != nil {
		log.Printf("[Audit-Consumer] unmarshal error: %v", err)
		return nil // 解析失败不重试，丢弃消息
	}
	userInfo, err := tc.GetUserProfile(ctx, payload.UserID, 0)
	if err != nil {
		return err
	}
	if userInfo.FollowerCount <= 1000 {
		// 小 V：从 Redis 粉丝 ZSet 读全量粉丝
		allFansKey := cache.UserFollowersKey(payload.UserID)
		fans, err := iredis.Client.ZRange(ctx, allFansKey, 0, -1).Result()
		if err != nil {
			return nil
		}
		fans_int, err := StringSliceToInt64Slice(fans)
		if err != nil {
			return nil
		}
		return tc.sendTimePush(ctx, payload, fans_int, 1)
	}

	// 大 V：分批从 v:active_followers:{uid} 读活跃粉丝，每批独立推送
	return tc.pushLargeV(ctx, payload)
}

// pushLargeV 大 V 推送：分批读活跃粉丝，每批发送一条 timeline_push 消息。
func (tc *TimeLineConsumer) pushLargeV(ctx context.Context, payload struct {
	NoteID     int64     `json:"note_id"`
	UserID     int64     `json:"user_id"`
	CreateTime time.Time `json:"create_time"`
}) error {
	activeFansKey := cache.VActiveFollowersKey(payload.UserID)
	const batchSize = 1000
	var offset int64

	for {
		// 分批读 ZSet（按 score 倒序，每批 1000）
		fans, err := iredis.Client.ZRevRange(ctx, activeFansKey, offset, offset+batchSize-1).Result()
		if err != nil {
			log.Printf("[timeline-Consumer] read active fans error: v=%d err=%v", payload.UserID, err)
			return nil
		}
		if len(fans) == 0 {
			break
		}

		fansInt, err := StringSliceToInt64Slice(fans)
		if err != nil {
			return nil
		}

		// 每批独立推送
		if err := tc.sendTimePush(ctx, payload, fansInt, 2); err != nil {
			log.Printf("[timeline-Consumer] push batch error: v=%d offset=%d err=%v", payload.UserID, offset, err)
			return err
		}

		// 不足一批说明已读完
		if len(fans) < batchSize {
			break
		}
		offset += batchSize
	}

	return nil
}

// sendTimePush 发送推送消息到 timeline_push topic。
// taskType: 1=小V全量推送, 2=大V活跃粉丝推送。
func (tc *TimeLineConsumer) sendTimePush(ctx context.Context, payload struct {
	NoteID     int64     `json:"note_id"`
	UserID     int64     `json:"user_id"`
	CreateTime time.Time `json:"create_time"`
}, fans []int64, taskType int) error {
	data, err := json.Marshal(TimePush{
		UserId:     payload.UserID,
		Fans:       fans,
		TaskId:     taskType,
		LastFanId:  0,
		NoteId:     payload.NoteID,
		CreateTime: payload.CreateTime,
	})
	if err != nil {
		return nil
	}

	msgKey := strconv.FormatInt(payload.NoteID, 10) + "_" + strconv.Itoa(taskType)
	return tc.prod.Send(ctx, "timeline_push", msgKey, string(data))
}
func StringSliceToInt64Slice(strs []string) ([]int64, error) {
	if strs == nil {
		return nil, nil
	}
	nums := make([]int64, len(strs)) // 预分配
	for i, s := range strs {
		n, err := strconv.ParseInt(s, 10, 64)
		if err != nil {
			return nil, fmt.Errorf("索引 %d 的值 %q 无法转换为 int64: %w", i, s, err)
		}
		nums[i] = n
	}
	return nums, nil
}
