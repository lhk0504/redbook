package consumer

import (
	"context"
	"encoding/json"
	"log"
	"os"
	"time"

	"redbook/internal/pkg/cache"
	iredis "redbook/internal/pkg/redis"
	"redbook/internal/social"

	"github.com/apache/rocketmq-client-go/v2"
	"github.com/apache/rocketmq-client-go/v2/consumer"
	"github.com/apache/rocketmq-client-go/v2/primitive"
	"github.com/apache/rocketmq-client-go/v2/rlog"
	"github.com/redis/go-redis/v9"
)

var (
	followCacheAddScript    *redis.Script
	followCacheRemoveScript *redis.Script
)

func init() {
	base := "scripts/lua"
	addBytes, err := os.ReadFile(base + "/follow_cache_add.lua")
	if err != nil {
		panic("load follow_cache_add.lua failed: " + err.Error())
	}
	removeBytes, err := os.ReadFile(base + "/follow_cache_remove.lua")
	if err != nil {
		panic("load follow_cache_remove.lua failed: " + err.Error())
	}
	followCacheAddScript = redis.NewScript(string(addBytes))
	followCacheRemoveScript = redis.NewScript(string(removeBytes))
}

// FollowConsumer 关注消费者。
// 监听 redbook-social_follow topic，异步更新 Redis 缓存 + DB 计数。
type FollowConsumer struct {
	consumer   rocketmq.PushConsumer
	followRepo *social.SocialRepository
}

func NewFollowConsumer(nameServer string, followRepo *social.SocialRepository) (*FollowConsumer, error) {
	fc := &FollowConsumer{followRepo: followRepo}

	rlog.SetLogLevel("warn")

	c, err := rocketmq.NewPushConsumer(
		consumer.WithNameServer([]string{nameServer}),
		consumer.WithGroupName("redbook-follow-consumer"),
		consumer.WithConsumeGoroutineNums(1),
	)
	if err != nil {
		return nil, err
	}

	if err := c.Subscribe("redbook-social_follow", consumer.MessageSelector{}, fc.handle); err != nil {
		return nil, err
	}

	if err := c.Start(); err != nil {
		return nil, err
	}

	fc.consumer = c
	log.Println("[Follow-Consumer] started, listening on redbook-social_follow")
	return fc, nil
}

func (fc *FollowConsumer) handle(ctx context.Context, msgs ...*primitive.MessageExt) (consumer.ConsumeResult, error) {
	for _, msg := range msgs {
		if err := fc.process(ctx, msg); err != nil {
			log.Printf("[Follow-Consumer] process error: err=%v", err)
			return consumer.ConsumeRetryLater, nil
		}
	}
	return consumer.ConsumeSuccess, nil
}

func (fc *FollowConsumer) process(ctx context.Context, msg *primitive.MessageExt) error {
	var payload struct {
		Action   string `json:"action"`
		UserID   int64  `json:"user_id"`
		TargetID int64  `json:"target_id"`
	}
	if err := json.Unmarshal(msg.Body, &payload); err != nil {
		log.Printf("[Follow-Consumer] unmarshal error: %v", err)
		return nil
	}

	myFollowingKey := cache.UserFollowingKey(payload.UserID)
	targetFollowersKey := cache.UserFollowersKey(payload.TargetID)
	myCountKey := cache.UserCountKey(payload.UserID)
	targetCountKey := cache.UserCountKey(payload.TargetID)

	keys := []string{myFollowingKey, targetFollowersKey, myCountKey, targetCountKey}

	switch payload.Action {
	case "follow:add":
		ts := time.Now().UnixMicro()
		// Redis 缓存更新
		_, err := followCacheAddScript.Run(ctx, iredis.Client, keys,
			payload.TargetID, payload.UserID, ts,
		).Result()
		if err != nil {
			return err
		}
		// DB 计数更新
		if err := fc.followRepo.UpdateFollowCount(ctx, payload.UserID, 1); err != nil {
			return err
		}
		if err := fc.followRepo.UpdateFollowerCount(ctx, payload.TargetID, 1); err != nil {
			return err
		}

	case "follow:remove":
		// Redis 缓存更新
		_, err := followCacheRemoveScript.Run(ctx, iredis.Client, keys,
			payload.TargetID, payload.UserID,
		).Result()
		if err != nil {
			return err
		}
		// DB 计数更新
		if err := fc.followRepo.UpdateFollowCount(ctx, payload.UserID, -1); err != nil {
			return err
		}
		if err := fc.followRepo.UpdateFollowerCount(ctx, payload.TargetID, -1); err != nil {
			return err
		}

	default:
		log.Printf("[Follow-Consumer] unknown action: %s", payload.Action)
	}
	return nil
}

func (fc *FollowConsumer) Shutdown() error {
	if fc.consumer != nil {
		return fc.consumer.Shutdown()
	}
	return nil
}
