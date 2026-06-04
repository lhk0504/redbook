package redis_lock

import (
	"context"
	"fmt"
	"redbook/internal/pkg/redis-lock/utils"

	"sync/atomic"
	"time"

	"github.com/redis/go-redis/v9"
)

const (
	// 默认连接池超过 10 s 释放连接
	DefaultIdleTimeoutSeconds = 10
	// 默认最大激活连接数
	DefaultMaxActive = 100
	// 默认最大空闲连接数
	DefaultMaxIdle = 20

	// 默认的分布式锁过期时间
	DefaultLockExpireSeconds = 30 * 1000
	// 看门狗工作时间间隙
	WatchDogWorkStepSeconds = 10 * 1000
	blockWaitingSeconds     = 10
	leaseTime               = 5
)

var lockScript = redis.NewScript(LuaLockWithExp)
var renewScript = redis.NewScript(RenewScript)
var unlockScript = redis.NewScript(UnlockScript)

type RedisLock struct {
	client *redis.Client
	// 看门狗运作标识
	runningDog int32
	// 停止看门狗
	stopDog context.CancelFunc
	key     string
	field   string
}

func (rl *RedisLock) getChannelKey() string {
	return fmt.Sprintf("go_redisson_lock__channel:%s", rl.key)
}

// 分布式锁的key是用户传入的，val是设备id + 进程id + 协程id
func (rl *RedisLock) tryLock(ctx context.Context) (interface{}, error) {
	// 获取协程持有者标识
	result, err := lockScript.Run(ctx, rl.client, []string{rl.key}, DefaultLockExpireSeconds, rl.field).Result()
	if err != nil {
		return nil, err
	}

	return result, nil
}

func (rl *RedisLock) lock(ctx context.Context) (interface{}, error) {
	result, err := lockScript.Run(ctx, rl.client, []string{rl.key}, DefaultLockExpireSeconds, rl.field).Result()
	// 发生错误直接返回
	if err != nil {
		return nil, err
	}
	// 加锁成功
	if result == nil {
		// 启动看门狗
		rl.watchDog(ctx)
		return nil, nil
	}
	// 加锁失败返回的人是过期时间
	ttl := result.(int64)
	// 后台开始轮询
	err = rl.blockingLock(ctx, ttl)
	if err != nil {
		return nil, err
	}

	// blockingLock 成功获取锁，启动看门狗
	rl.watchDog(ctx)
	return nil, nil
}
func (rl *RedisLock) blockingLock(ctx context.Context, ttl int64) error {
	// 阻塞模式等锁时间上限
	timeoutCh := time.After(time.Duration(ttl) * time.Millisecond)
	sub := rl.client.Subscribe(ctx, rl.getChannelKey())
	defer sub.Close() // 函数退出时关闭
	ch := sub.Channel()
	for {
		// 尝试取锁
		result, err := rl.tryLock(ctx)
		// 发生错误加锁失败
		if err != nil {
			return err
		}

		// 加锁成功
		if result == nil {
			return nil
		}
		select {
		case <-ch: // 收到释放消息，停止阻塞，提前唤醒去抢锁
		// ctx 终止了
		case <-ctx.Done():
			return fmt.Errorf("lock failed, ctx timeout, err: %w", ctx.Err())
			// 阻塞等锁达到上限时间
		case <-timeoutCh:
			return fmt.Errorf("block waiting time out, err: lock is acquired by others")
		}
	}
}
func (rl *RedisLock) watchDog(ctx context.Context) {
	deadline := time.After(30 * time.Second)
	for !atomic.CompareAndSwapInt32(&rl.runningDog, 0, 1) {
		select {
		case <-deadline:
			return // 超时放弃，不启动看门狗
		case <-ctx.Done():
			return
		default:
			time.Sleep(10 * time.Millisecond) // 短暂让出 CPU
		}
	}
	// 启动看门狗.
	ctx, rl.stopDog = context.WithCancel(ctx)
	go func() {
		defer atomic.StoreInt32(&rl.runningDog, 0)
		rl.runWatchDog(ctx)
	}()
}
func (rl *RedisLock) runWatchDog(ctx context.Context) {
	ticker := time.NewTicker(WatchDogWorkStepSeconds * time.Millisecond)
	defer ticker.Stop()

	// 没10秒触发一次
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			// 看门狗负责在用户未显式解锁时，持续为分布式锁进行续期
			// 通过 lua 脚本，延期之前会确保保证锁仍然属于自己
			// 为避免因为网络延迟而导致锁被提前释放的问题，watch dog 续约时需要把锁的过期时长额外增加 5 s
			res, err := renewScript.Run(ctx, rl.client, []string{rl.key}, DefaultLockExpireSeconds, rl.field).Result()
			if err != nil {
				return
			}
			if v, ok := res.(int64); !ok || v == 0 {
				return
			}
		}
	}

}

func (rl *RedisLock) unlock(ctx context.Context) (bool, error) {
	b, err := unlockScript.Run(ctx, rl.client, []string{rl.key, rl.getChannelKey()}, 0, DefaultLockExpireSeconds, rl.field).Result()
	if err != nil {
		return false, err
	}
	if v, ok := b.(int64); ok && v == 1 {
		// 停止看门狗
		if rl.stopDog != nil {
			rl.stopDog()
		}
		return true, nil
	}
	return false, nil
}
func (rl *RedisLock) Lock(ctx context.Context) error {
	_, err := rl.lock(ctx)
	if err != nil {
		return err
	}
	return nil
}
func (rl *RedisLock) UnLock(ctx context.Context) (bool, error) {
	b, err := rl.unlock(ctx)
	return b, err
}
func (rl *RedisLock) TryLock(ctx context.Context) (bool, error) {
	res, err := rl.tryLock(ctx)
	if err != nil {
		return false, err
	}
	if res == nil {
		rl.watchDog(ctx)
		return true, nil
	}
	return false, nil
}

func NewRedisLock(ctx context.Context, client *redis.Client, key string) (*RedisLock, error) {
	field, err := utils.GetMacAndProcessAndGoroutineIDStr()
	if err != nil {
		return nil, err
	}
	return &RedisLock{
		client: client,
		field:  field,
		key:    key,
	}, nil
}
