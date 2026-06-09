package consumer

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"strconv"
	"time"

	"redbook/internal/mq/producer"
	"redbook/internal/pkg/cache"
	iredis "redbook/internal/pkg/redis"

	"github.com/apache/rocketmq-client-go/v2"
	"github.com/apache/rocketmq-client-go/v2/consumer"
	"github.com/apache/rocketmq-client-go/v2/primitive"
	"github.com/apache/rocketmq-client-go/v2/rlog"
	"github.com/redis/go-redis/v9"
)

// UserProfileQuerier 用户信息查询接口，解耦 user 模块。
type UserProfileQuerier interface {
	GetUserProfile(ctx context.Context, userID int64, count int64) (FollowerCountGetter, error)
}

// FollowerCountGetter 获取粉丝数接口。
type FollowerCountGetter interface {
	GetFollowerCount() int64
}

// TimeLineConsumer 订阅笔记发布事件，推送到粉丝收件箱。
type TimeLineConsumer struct {
	consumer rocketmq.PushConsumer
	userQ    UserProfileQuerier
	prod     producer.Producer
}

func NewTimeLineConsumer(nameServer string, userQ UserProfileQuerier, prod producer.Producer) (*TimeLineConsumer, error) {
	tc := &TimeLineConsumer{userQ: userQ, prod: prod}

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
	var payload struct {
		NoteID     int64     `json:"note_id"`
		UserID     int64     `json:"user_id"`
		CreateTime time.Time `json:"create_time"`
	}
	if err := json.Unmarshal(msg.Body, &payload); err != nil {
		log.Printf("[timeline-Consumer] unmarshal error: %v", err)
		return nil
	}

	userInfo, err := tc.userQ.GetUserProfile(ctx, payload.UserID, 0)
	if err != nil {
		return err
	}

	if userInfo.GetFollowerCount() <= 1000 {
		return tc.pushSmallV(ctx, payload)
	}

	return tc.pushLargeV(ctx, payload)
}

// pushSmallV 小 V 推送：读全量粉丝，单批推送。
func (tc *TimeLineConsumer) pushSmallV(ctx context.Context, payload struct {
	NoteID     int64     `json:"note_id"`
	UserID     int64     `json:"user_id"`
	CreateTime time.Time `json:"create_time"`
}) error {
	allFansKey := cache.UserFollowersKey(payload.UserID)
	fans, err := iredis.Client.ZRange(ctx, allFansKey, 0, -1).Result()
	if err != nil {
		return fmt.Errorf("read followers: %w", err)
	}
	fansInt, err := stringSliceToInt64Slice(fans)
	if err != nil {
		return fmt.Errorf("parse followers: %w", err)
	}
	return tc.sendTimePush(ctx, payload, fansInt, 1)
}

// pushLargeV 大 V 推送：分批读活跃粉丝，每批独立推送。
// 使用 ZREVRANGEBYSCORE 游标分页，避免 offset 分页的 O(N²) 性能问题。
func (tc *TimeLineConsumer) pushLargeV(ctx context.Context, payload struct {
	NoteID     int64     `json:"note_id"`
	UserID     int64     `json:"user_id"`
	CreateTime time.Time `json:"create_time"`
}) error {
	activeFansKey := cache.VActiveFollowersKey(payload.UserID)
	const batchSize int64 = 1000
	var taskId int = 1
	lastScore := "+inf"

	for {
		// 游标分页：按 score 降序取一批，WithScores 获取 score 避免额外 ZScore 调用
		results, err := iredis.Client.ZRevRangeByScoreWithScores(ctx, activeFansKey, &redis.ZRangeBy{
			Min:   "-inf",
			Max:   lastScore,
			Count: batchSize,
		}).Result()
		if err != nil {
			return fmt.Errorf("read active fans: %w", err)
		}
		if len(results) == 0 {
			break
		}

		members := make([]string, len(results))
		for i, r := range results {
			members[i] = r.Member.(string)
		}

		fansInt, err := stringSliceToInt64Slice(members)
		if err != nil {
			return fmt.Errorf("parse active fans: %w", err)
		}

		if err := tc.sendTimePush(ctx, payload, fansInt, taskId); err != nil {
			return fmt.Errorf("push batch taskId=%d: %w", taskId, err)
		}

		if len(results) < int(batchSize) {
			break
		}

		// 用最后一条的 score 作为下一页游标，( 表示不包含该值
		lastScore = fmt.Sprintf("(%f", results[len(results)-1].Score)
		taskId++
	}

	return nil
}

// sendTimePush 发送推送消息到 timeline_push topic。
func (tc *TimeLineConsumer) sendTimePush(ctx context.Context, payload struct {
	NoteID     int64     `json:"note_id"`
	UserID     int64     `json:"user_id"`
	CreateTime time.Time `json:"create_time"`
}, fans []int64, taskId int) error {
	data, err := json.Marshal(TimePush{
		UserId:     payload.UserID,
		Fans:       fans,
		TaskId:     taskId,
		LastFanId:  0,
		NoteId:     payload.NoteID,
		CreateTime: payload.CreateTime,
	})
	if err != nil {
		return fmt.Errorf("marshal TimePush: %w", err)
	}

	msgKey := strconv.FormatInt(payload.NoteID, 10) + "_" + strconv.Itoa(taskId)
	return tc.prod.Send(ctx, "timeline_push", msgKey, string(data))
}

func stringSliceToInt64Slice(strs []string) ([]int64, error) {
	if strs == nil {
		return nil, nil
	}
	nums := make([]int64, len(strs))
	for i, s := range strs {
		n, err := strconv.ParseInt(s, 10, 64)
		if err != nil {
			return nil, fmt.Errorf("索引 %d 的值 %q 无法转换为 int64: %w", i, s, err)
		}
		nums[i] = n
	}
	return nums, nil
}

func (tc *TimeLineConsumer) Shutdown() error {
	if tc.consumer != nil {
		return tc.consumer.Shutdown()
	}
	return nil
}
