package middleware

import (
	_ "embed"
	"fmt"
	"time"

	"redbook/internal/pkg/errcode"
	iredis "redbook/internal/pkg/redis"
	"redbook/internal/pkg/response"

	"github.com/gin-gonic/gin"
	"github.com/redis/go-redis/v9"
)

//go:embed ratelimit.lua
var ratelimitLua string

var ratelimitScript = redis.NewScript(ratelimitLua)

// RateLimitConfig 限流配置。
type RateLimitConfig struct {
	Rate     float64 // 每秒生成的令牌数
	Capacity int64   // 桶的最大容量
}

// RateLimit 返回令牌桶限流中间件。
// keyFunc 用于生成限流 key（如按用户ID、IP、接口路径等）。
func RateLimit(cfg RateLimitConfig, keyFunc func(*gin.Context) string) gin.HandlerFunc {
	return func(c *gin.Context) {
		key := fmt.Sprintf("rate_limit:%s", keyFunc(c))
		now := float64(time.Now().UnixMilli()) / 1000.0

		result, err := ratelimitScript.Run(c, iredis.Client,
			[]string{key},
			cfg.Rate, cfg.Capacity, now, 1,
		).Int64()

		if err != nil {
			// Redis 异常不限流，放行
			c.Next()
			return
		}

		if result == 0 {
			response.Error(c, errcode.ErrRateLimit)
			c.Abort()
			return
		}

		c.Next()
	}
}

// ByUserID 按用户ID生成限流key（需在Auth中间件之后使用）。
func ByUserID(c *gin.Context) string {
	claims := GetClaims(c)
	if claims != nil {
		return fmt.Sprintf("uid:%d:%s", claims.UserID, c.FullPath())
	}
	return fmt.Sprintf("ip:%s:%s", c.ClientIP(), c.FullPath())
}

// ByIP 按IP生成限流key。
func ByIP(c *gin.Context) string {
	return fmt.Sprintf("ip:%s:%s", c.ClientIP(), c.FullPath())
}

// RateLimitByUserID 返回按用户ID限流的中间件（需在Auth之后使用）。
// rate: 每秒令牌数，capacity: 桶容量。
func RateLimitByUserID(rate float64, capacity int64) gin.HandlerFunc {
	return RateLimit(RateLimitConfig{Rate: rate, Capacity: capacity}, ByUserID)
}

// RateLimitByIP 返回按IP限流的中间件。
func RateLimitByIP(rate float64, capacity int64) gin.HandlerFunc {
	return RateLimit(RateLimitConfig{Rate: rate, Capacity: capacity}, ByIP)
}

// RateLimitGlobal 返回全局限流中间件。
// 所有请求共享同一个令牌桶，保护服务整体不被打爆。
func RateLimitGlobal(rate float64, capacity int64) gin.HandlerFunc {
	return RateLimit(RateLimitConfig{Rate: rate, Capacity: capacity}, func(c *gin.Context) string {
		return "global"
	})
}
