package feed

import (
	"context"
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
	refreshInterval = 5 * time.Minute // 刷新间隔
	batchSizeLargeV = 100              // 每批拉取的大 V 数量
	batchSizeFans   = 1000             // 每个大 V 拉取粉丝的批次大小
	concurrency     = 10               // 并发处理大 V 的 goroutine 数
	activeDays      = 7                // 活跃判断天数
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
		processBatch(ctx, db, userIDs)
	}

	log.Printf("[ActiveFollower] refresh done, processed %d large V", total)
}

// processBatch 并发处理一批大 V 的活跃粉丝刷新。
func processBatch(ctx context.Context, db *gorm.DB, largeVIDs []int64) {
	g, gctx := errgroup.WithContext(ctx)
	g.SetLimit(concurrency)

	for _, vID := range largeVIDs {
		vID := vID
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
		activeIDs := batchCheckActive(ctx, fanIDs)

		if len(activeIDs) > 0 {
			members := make([]redis.Z, len(activeIDs))
			for i, uid := range activeIDs {
				members[i] = redis.Z{Score: float64(time.Now().Unix()), Member: strconv.FormatInt(uid, 10)}
			}
			iredis.Client.ZAdd(ctx, newKey, members...)
		}
	}

	// 原子替换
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

	pipe := iredis.Client.Pipeline()
	cmds := make([]*redis.IntCmd, len(userIDs)*activeDays)

	for i, uid := range userIDs {
		for j, date := range dates {
			cmds[i*activeDays+j] = pipe.GetBit(ctx, cache.UserActiveKey(date), uid)
		}
	}
	pipe.Exec(ctx)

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
