// Package redis 提供 Redis 客户端连接初始化和通用操作封装。
//
// 使用方式：
//   - main.go 中调用 redis.Init(&config.Conf.Redis) 初始化连接
//   - 通过 redis.Client 访问全局客户端实例
package redis

import (
	"context"
	"fmt"
	"strings"
	"time"

	"redbook/config"

	"github.com/redis/go-redis/v9"
)

// Client 全局 Redis 客户端，Init 后可用。
var Client *redis.Client

const NOTEISEXISTBLOOM = "note:bloom:exists"
const USERISEXISTBLOOM = "user:bloom:exists"

// Init 初始化 Redis 连接并测试连通性。
func Init(cfg *config.RedisConfig) error {
	Client = redis.NewClient(&redis.Options{
		Addr:     cfg.Addr(),
		Password: cfg.Password,
		DB:       cfg.DB,
		PoolSize: cfg.PoolSize,
	})

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)

	// 初始化 笔记过滤 布隆过滤器
	createBloom(ctx, NOTEISEXISTBLOOM, 10000000, 0.001)
	// 初始化 用户过滤 布隆过滤器
	createBloom(ctx, USERISEXISTBLOOM, 10000000, 0.001)
	defer cancel()

	if err := Client.Ping(ctx).Err(); err != nil {
		return fmt.Errorf("connect redis: %w", err)
	}
	return nil
}

func createBloom(ctx context.Context, filterKey string, expectedCapacity int64, errorRate float32) {
	err := Client.Do(ctx, "BF.RESERVE", filterKey, errorRate, expectedCapacity).Err()
	if err != nil && !strings.Contains(err.Error(), "key already exists") {
		// 如果是其他错误（如连接失败），需要处理；如果只是 key 已存在，则忽略即可
		fmt.Printf("BF.RESERVE error: %v", err)
		return
	}
}
