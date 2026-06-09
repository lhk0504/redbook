# 用户活跃状态记录（Bitmap）Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** 使用 Redis Bitmap 记录用户每日活跃状态，为后续 Feed 推送、大 V 活跃粉丝筛选提供数据基础。

**Architecture:** 每天一个 Bitmap key (`user:active:{yyyyMMdd}`)，用户有活跃行为时 SETBIT 置 1，7 天自动过期。中间件挂在 Feed、互动、发布路由上。

**Tech Stack:** Redis Bitmap, Go, Gin middleware

---

## File Map

| 文件 | 操作 | 职责 |
|------|------|------|
| `internal/pkg/cache/key.go` | Modify | 新增 `UserActiveKey(date)` 函数 |
| `internal/middleware/activity.go` | Create | 活跃标记中间件 |
| `internal/http/router.go` | Modify | 挂载中间件到指定路由 |

---

### Task 1: 缓存 Key 函数

**Files:**
- Modify: `internal/pkg/cache/key.go`

- [ ] **Step 1: 添加 UserActiveKey 函数**

在 `cache/key.go` 用户相关 key 区域添加：

```go
// UserActiveKey 用户每日活跃 Bitmap key。
// 格式：user:active:{yyyyMMdd}
// 每天一个 Bitmap，第 N 位 = 1 表示用户 N 当天活跃。
// TTL：7 天，过期自动清理。
func UserActiveKey(date string) string {
	return fmt.Sprintf("user:active:%s", date)
}
```

- [ ] **Step 2: 编译验证**

Run: `go build ./...`
Expected: 无报错

---

### Task 2: 活跃标记中间件

**Files:**
- Create: `internal/middleware/activity.go`

- [ ] **Step 1: 创建活跃标记中间件**

```go
package middleware

import (
	"fmt"
	"time"

	iredis "redbook/internal/pkg/redis"
	"redbook/internal/pkg/cache"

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
		iredis.Client.ExpireNX(c, key, 7*24*time.Hour)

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
```

- [ ] **Step 2: 编译验证**

Run: `go build ./...`
Expected: 无报错

---

### Task 3: 注册中间件到路由

**Files:**
- Modify: `internal/http/router.go`

- [ ] **Step 1: 在需要追踪的路由组上挂载中间件**

在 Feed、互动、发布路由组上添加 `middleware.TrackActivity()`：

```go
// Feed 路由（公开，但登录用户追踪活跃）
feedGroup := r.Group("/api/feed", middleware.TrackActivity())

// 互动路由（需登录）
likeAuth := r.Group("/api/like", middleware.Auth(), middleware.TrackActivity())

// 发布路由（需登录）
noteAuth := r.Group("/api/note", middleware.Auth(), middleware.TrackActivity())

// 社交路由（需登录）
socialAuth := r.Group("/api/user", middleware.Auth(), middleware.TrackActivity())
```

- [ ] **Step 2: 编译验证**

Run: `go build ./...`
Expected: 无报错

- [ ] **Step 3: 提交**

```bash
git add internal/pkg/cache/key.go internal/middleware/activity.go internal/http/router.go
git commit -m "feat: add user activity tracking with Redis Bitmap"
```
