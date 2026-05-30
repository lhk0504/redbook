package feed

import (
	"context"
	"fmt"
	"strconv"
	"time"

	"redbook/internal/pkg/cache"
	"redbook/internal/pkg/errcode"
	iredis "redbook/internal/pkg/redis"

	"github.com/gin-gonic/gin"
	"github.com/redis/go-redis/v9"
	"gorm.io/gorm"
)

// FeedService Feed 流服务。
type FeedService struct {
	db *gorm.DB
}

// NewFeedService 创建 Feed 服务。
func NewFeedService(db *gorm.DB) *FeedService {
	return &FeedService{db: db}
}

// FeedItem Feed 列表项。
type FeedItem struct {
	ID        int64     `json:"id"`
	UserID    int64     `json:"user_id"`
	Title     string    `json:"title"`
	Content   string    `json:"content"`
	Images    string    `json:"images"`
	City      string    `json:"city"`
	CreatedAt time.Time `json:"created_at"`
}

// DiscoverFeed 发现页（按发布时间倒序，冷热分离）。
func (s *FeedService) DiscoverFeed(ctx *gin.Context, cursor int64, limit int) ([]*FeedItem, int64, bool, error) {
	var noteIDs []string
	var err error

	// 1. 热数据：从 Redis ZSet 获取
	if cursor == 0 {
		// 首页：ZREVRANGE 0 limit-1
		noteIDs, err = iredis.Client.ZRevRange(ctx, cache.FeedDiscoverKey(), 0, int64(limit-1)).Result()
	} else {
		// 翻页：ZREVRANGEBYSCORE (cursor +inf LIMIT
		noteIDs, err = iredis.Client.ZRevRangeByScore(ctx, cache.FeedDiscoverKey(), &redis.ZRangeBy{
			Min:   fmt.Sprintf("(%d", cursor),
			Max:   "+inf",
			Count: int64(limit),
		}).Result()
	}
	if err != nil && err != redis.Nil {
		return nil, 0, false, errcode.ErrRedis
	}

	// 2. 判断是否需要冷数据补充
	hasMore := len(noteIDs) >= limit
	var results []*FeedItem

	if len(noteIDs) > 0 {
		// 从 Redis 获取的 note_id 批量查询笔记详情
		results = s.batchGetNotes(ctx, noteIDs)
	}

	// 3. 冷数据：Redis 不足时从 DB 补充
	if len(results) < limit {
		remaining := limit - len(results)
		var dbCursor int64

		if len(results) > 0 {
			// 用最后一条的 score 作为 DB 游标
			dbCursor = results[len(results)-1].CreatedAt.UnixMicro()
		} else {
			dbCursor = cursor
		}

		coldResults, err := s.getFromDB(ctx, dbCursor, remaining)
		if err != nil {
			return nil, 0, false, err
		}
		results = append(results, coldResults...)
		hasMore = len(coldResults) >= remaining
	}

	// 4. 计算 next_cursor
	var nextCursor int64
	if len(results) > 0 {
		nextCursor = results[len(results)-1].CreatedAt.UnixMicro()
	}

	return results, nextCursor, hasMore, nil
}

// batchGetNotes 批量查询笔记详情（Redis 优先 + DB 回源）。
func (s *FeedService) batchGetNotes(ctx context.Context, noteIDs []string) []*FeedItem {
	if len(noteIDs) == 0 {
		return nil
	}

	// 1. Pipeline 批量查 Redis 缓存
	pipe := iredis.Client.Pipeline()
	cmds := make([]*redis.MapStringStringCmd, len(noteIDs))
	for i, id := range noteIDs {
		cmds[i] = pipe.HGetAll(ctx, cache.NoteKey(parseID(id)))
	}
	pipe.Exec(ctx)

	// 2. 分离命中和未命中
	results := make([]*FeedItem, 0, len(noteIDs))
	missedIDs := make([]int64, 0)

	for i, cmd := range cmds {
		data, err := cmd.Result()
		if err != nil || len(data) == 0 {
			missedIDs = append(missedIDs, parseID(noteIDs[i]))
			continue
		}
		item := parseNoteCache(data)
		if item != nil {
			results = append(results, item)
		}
	}

	// 3. 缓存未命中，回源 DB
	if len(missedIDs) > 0 {
		dbResults, err := s.batchGetFromDB(ctx, missedIDs)
		if err == nil {
			results = append(results, dbResults...)
		}
	}

	return results
}

// batchGetFromDB 从 MySQL 批量查询笔记详情。
func (s *FeedService) batchGetFromDB(ctx context.Context, ids []int64) ([]*FeedItem, error) {
	var notes []struct {
		ID        int64     `gorm:"column:id"`
		UserID    int64     `gorm:"column:user_id"`
		Title     string    `gorm:"column:title"`
		Content   string    `gorm:"column:content"`
		Images    string    `gorm:"column:images"`
		City      string    `gorm:"column:city"`
		CreatedAt time.Time `gorm:"column:created_at"`
	}

	if err := s.db.WithContext(ctx).
		Table("t_note").
		Where("id IN ? AND status = 2", ids).
		Scan(&notes).Error; err != nil {
		return nil, err
	}

	results := make([]*FeedItem, len(notes))
	for i, n := range notes {
		results[i] = &FeedItem{
			ID:        n.ID,
			UserID:    n.UserID,
			Title:     n.Title,
			Content:   n.Content,
			Images:    n.Images,
			City:      n.City,
			CreatedAt: n.CreatedAt,
		}
	}
	return results, nil
}

// parseNoteCache 从 Redis Hash 解析笔记详情。
func parseNoteCache(data map[string]string) *FeedItem {
	id, _ := strconv.ParseInt(data["id"], 10, 64)
	userID, _ := strconv.ParseInt(data["user_id"], 10, 64)
	createdAt, _ := time.Parse(time.RFC3339, data["created_at"])

	return &FeedItem{
		ID:        id,
		UserID:    userID,
		Title:     data["title"],
		Content:   data["content"],
		Images:    data["images"],
		City:      data["city"],
		CreatedAt: createdAt,
	}
}

func parseID(s string) int64 {
	id, _ := strconv.ParseInt(s, 10, 64)
	return id
}

// getFromDB 从 MySQL 获取冷数据（游标分页）。
func (s *FeedService) getFromDB(ctx context.Context, cursor int64, limit int) ([]*FeedItem, error) {
	var notes []struct {
		ID        int64     `gorm:"column:id"`
		UserID    int64     `gorm:"column:user_id"`
		Title     string    `gorm:"column:title"`
		Content   string    `gorm:"column:content"`
		Images    string    `gorm:"column:images"`
		City      string    `gorm:"column:city"`
		CreatedAt time.Time `gorm:"column:created_at"`
	}

	q := s.db.WithContext(ctx).
		Table("t_note").
		Where("status = 2").
		Order("created_at DESC").
		Limit(limit)

	if cursor > 0 {
		cursorTime := time.UnixMicro(cursor)
		q = q.Where("created_at < ?", cursorTime)
	}

	if err := q.Scan(&notes).Error; err != nil {
		return nil, errcode.ErrDB
	}

	results := make([]*FeedItem, len(notes))
	for i, n := range notes {
		results[i] = &FeedItem{
			ID:        n.ID,
			UserID:    n.UserID,
			Title:     n.Title,
			Content:   n.Content,
			Images:    n.Images,
			City:      n.City,
			CreatedAt: n.CreatedAt,
		}
	}
	return results, nil
}
