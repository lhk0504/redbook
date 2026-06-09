package middleware

import (
	"context"
	"time"

	"redbook/internal/pkg/cache"
	iredis "redbook/internal/pkg/redis"

	"github.com/gin-gonic/gin"
)

// TrackActivity 活跃标记中间件。
// 用户请求时，将当天对应的 Bitmap 位置 1。
// key 自动过期 7 天，无需手动清理。
func TrackActivity() gin.HandlerFunc {
	return func(c *gin.Context) {
		claims := GetClaims(c)
		if claims == nil {
			c.Next()
			return
		}

		today := time.Now().Format("20060102")
		key := cache.UserActiveKey(today)

		// SETBIT user:active:{date} {user_id} 1
		iredis.Client.SetBit(c, key, claims.UserID, 1)
		// 设置 7 天过期（只在 key 不存在时设置，避免重复续期）
		iredis.Client.ExpireNX(c, key, cache.UserActiveTTL)

		c.Next()
	}
}

// IsUserActive 判断用户最近 N 天是否活跃。
func IsUserActive(ctx context.Context, userID int64, days int) bool {
	now := time.Now()
	for i := 0; i < days; i++ {
		date := now.AddDate(0, 0, -i).Format("20060102")
		key := cache.UserActiveKey(date)
		val, err := iredis.Client.GetBit(ctx, key, userID).Result()
		if err == nil && val == 1 {
			return true
		}
	}
	return false
}
