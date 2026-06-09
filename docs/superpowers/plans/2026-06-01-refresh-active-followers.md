# 定时刷新大 V 活跃粉丝 Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** 后台定时任务每 5 分钟刷新大 V 的活跃粉丝 Redis Set，为 Feed 推送提供数据基础。

**Architecture:** 后台 goroutine 定时从 DB 分批拉取大 V 用户，对每个大 V 分批拉取粉丝，通过 Redis Bitmap 判断活跃状态，将活跃粉丝写入 `v:active_followers:{uid}` Set。使用 goroutine 池控制并发。

**Tech Stack:** Go, GORM, Redis Bitmap, errgroup 并发控制

---

## File Map

| 文件 | 操作 | 职责 |
|------|------|------|
| `internal/pkg/cache/key.go` | Modify | 新增 `VActiveFollowersKey` 函数 |
| `internal/feed/active_follower.go` | Create | 后台任务核心逻辑 |
| `cmd/server/main.go` | Modify | 启动后台 goroutine |

---

### Task 1: 缓存 Key 函数

**Files:**
- Modify: `internal/pkg/cache/key.go`

- [ ] **Step 1: 添加 VActiveFollowersKey 函数**

在 `cache/key.go` 用户相关 key 区域添加：

```go
// VActiveFollowersKey 大 V 活跃粉丝 Set key。
// 格式：v:active_followers:{user_id}
// 存储活跃粉丝的 user_id，由后台定时任务每 5 分钟刷新。
func VActiveFollowersKey(userID int64) string {
	return fmt.Sprintf("v:active_followers:%d", userID)
}

// LargeVThreshold 大 V 粉丝阈值。
const LargeVThreshold = 10000
```

- [ ] **Step 2: 编译验证**

Run: `go build ./...`
Expected: 无报错

---

### Task 2: 后台任务核心逻辑

**Files:**
- Create: `internal/feed/active_follower.go`

- [ ] **Step 1: 创建后台任务文件**

```go
package feed

import (
	"context"
	"fmt"
	"log"
	"strconv"
	"time"

	"redbook/internal/pkg/cache"
	iredis "redbook/internal/pkg/redis"

	"github.com/redis/go-redis/v9"
	"golang.org/x/sync/errgroup"
	"gorm.io/gorm"
)

const (
	refreshInterval  = 5 * time.Minute  // 刷新间隔
	batchSizeLargeV  = 100               // 每批拉取的大 V 数量
	batchSizeFans    = 1000              // 每个大 V 拉取粉丝的批次大小
	concurrency      = 10                // 并发处理大 V 的 goroutine 数
	activeDays       = 7                 // 活跃判断天数
)

// StartActiveFollowerRefresh 启动大 V 活跃粉丝刷新后台任务。
func StartActiveFollowerRefresh(ctx context.Context, db *gorm.DB) {
	log.Println("[ActiveFollower] started")
	ticker := time.NewTicker(refreshInterval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			log.Println("[ActiveFollower] stopped")
			return
		case <-ticker.C:
			refreshAll(ctx, db)
		}
	}
}

// refreshAll 分批处理所有大 V。
func refreshAll(ctx context.Context, db *gorm.DB) {
	var cursor int64
	total := 0

	for {
		// 分批查大 V
		var userIDs []int64
		err := db.WithContext(ctx).
			Table("t_user_count").
			Where("follower_count >= ?", cache.LargeVThreshold).
			Where("user_id > ?", cursor).
			Order("user_id ASC").
			Limit(batchSizeLargeV).
			Pluck("user_id", &userIDs).Error
		if err != nil {
			log.Printf("[ActiveFollower] query large V error: %v", err)
			return
		}

		if len(userIDs) == 0 {
			break
		}

		cursor = userIDs[len(userIDs)-1]
		total += len(userIDs)

		// 并发处理这一批大 V
		processBatch(ctx, db, userIDs)
	}

	log.Printf("[ActiveFollower] refresh done, processed %d large V", total)
}

// processBatch 并发处理一批大 V 的活跃粉丝刷新。
func processBatch(ctx context.Context, db *gorm.DB, largeVIDs []int64) {
	g, gctx := errgroup.WithContext(ctx)
	g.SetLimit(concurrency)

	for _, vID := range largeVIDs {
		vID := vID // capture
		g.Go(func() error {
			refreshOneLargeV(gctx, db, vID)
			return nil
		})
	}

	g.Wait()
}

// refreshOneLargeV 刷新单个大 V 的活跃粉丝 Set。
func refreshOneLargeV(ctx context.Context, db *gorm.DB, largeVID int64) {
	newKey := cache.VActiveFollowersKey(largeVID) + ":new"

	var cursor int64
	for {
		// 分批拉粉丝
		var fanIDs []int64
		err := db.WithContext(ctx).
			Table("t_follow").
			Where("followed_id = ? AND is_deleted = 0 AND id > ?", largeVID, cursor).
			Order("id ASC").
			Limit(batchSizeFans).
			Pluck("user_id", &fanIDs).Error
		if err != nil {
			log.Printf("[ActiveFollower] query fans error: v=%d err=%v", largeVID, err)
			return
		}

		if len(fanIDs) == 0 {
			break
		}

		cursor = fanIDs[len(fanIDs)-1]

		// 批量判断活跃（最近 7 天 Bitmap）
		activeIDs := batchCheckActive(ctx, fanIDs)

		// 写入新 Set
		if len(activeIDs) > 0 {
			members := make([]redis.Z, len(activeIDs))
			for i, uid := range activeIDs {
				members[i] = redis.Z{Score: float64(time.Now().Unix()), Member: strconv.FormatInt(uid, 10)}
			}
			iredis.Client.ZAdd(ctx, newKey, members...)
		}
	}

	// 原子替换：重命名新 Set 为正式 key
	oldKey := cache.VActiveFollowersKey(largeVID)
	iredis.Client.Del(ctx, oldKey)
	iredis.Client.Rename(ctx, newKey, oldKey)
}

// batchCheckActive 批量判断用户是否最近 N 天活跃。
func batchCheckActive(ctx context.Context, userIDs []int64) []int64 {
	now := time.Now()
	dates := make([]string, activeDays)
	for i := 0; i < activeDays; i++ {
		dates[i] = now.AddDate(0, 0, -i).Format("20060102")
	}

	// Pipeline 批量 GETBIT
	pipe := iredis.Client.Pipeline()
	cmds := make([]*redis.IntCmd, len(userIDs)*activeDays)

	for i, uid := range userIDs {
		for j, date := range dates {
			cmds[i*activeDays+j] = pipe.GetBit(ctx, cache.UserActiveKey(date), uid)
		}
	}
	pipe.Exec(ctx)

	// 检查结果：任意一天活跃即可
	var active []int64
	for i, uid := range userIDs {
		isActive := false
		for j := 0; j < activeDays; j++ {
			val, err := cmds[i*activeDays+j].Result()
			if err == nil && val == 1 {
				isActive = true
				break
			}
		}
		if isActive {
			active = append(active, uid)
		}
	}

	return active
}
```

- [ ] **Step 2: 编译验证**

Run: `go build ./...`
Expected: 无报错

---

### Task 3: 启动后台任务

**Files:**
- Modify: `cmd/server/main.go`

- [ ] **Step 1: 在 main.go 中启动后台任务**

在 MQ worker 启动之后添加：

```go
// 9. 启动大 V 活跃粉丝刷新任务
go feed.StartActiveFollowerRefresh(ctx, db)
```

需要在 import 中添加 `"redbook/internal/feed"`。

- [ ] **Step 2: 编译验证**

Run: `go build ./...`
Expected: 无报错

- [ ] **Step 3: 提交**

```bash
git add internal/pkg/cache/key.go internal/feed/active_follower.go cmd/server/main.go
git commit -m "feat: add background task to refresh large V active followers"
```

---

## 验证方式

启动服务后观察日志：

```
[ActiveFollower] started
[ActiveFollower] refresh done, processed 5 large V
```

手动检查 Redis：

```bash
# 查看某个大 V 的活跃粉丝数量
ZCARD v:active_followers:{user_id}

# 查看某个用户是否在大 V 的活跃粉丝列表中
ZSCORE v:active_followers:{large_v_uid} {fan_uid}
```
