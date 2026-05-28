// Package redis 提供 Redis 客户端连接初始化和通用操作封装。
//
// 使用方式：
//   - main.go 中调用 redis.Init(&config.Conf.Redis) 初始化连接
//   - 通过 redis.Client 访问全局客户端实例
package redis

import (
	"context"
	"fmt"
	"time"

	"redbook/config"

	"github.com/redis/go-redis/v9"
)

// Client 全局 Redis 客户端，Init 后可用。
var Client *redis.Client

// Init 初始化 Redis 连接并测试连通性。
func Init(cfg *config.RedisConfig) error {
	Client = redis.NewClient(&redis.Options{
		Addr:     cfg.Addr(),
		Password: cfg.Password,
		DB:       cfg.DB,
		PoolSize: cfg.PoolSize,
	})

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	if err := Client.Ping(ctx).Err(); err != nil {
		return fmt.Errorf("connect redis: %w", err)
	}
	return nil
}
