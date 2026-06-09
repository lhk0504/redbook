package feed

import (
	"container/heap"
	"context"
	_ "embed"
	"encoding/json"
	"fmt"
	"strconv"
	"time"

	"redbook/internal/middleware"
	"redbook/internal/note"
	"redbook/internal/pkg/cache"
	"redbook/internal/pkg/errcode"
	iredis "redbook/internal/pkg/redis"

	"github.com/gin-gonic/gin"
	"github.com/redis/go-redis/v9"
	"gorm.io/gorm"
)

//go:embed get_hot.lua
var getHotLua string

// FeedService Feed 流服务。
type FeedService struct {
	db          *gorm.DB
	noteService *note.NoteService
}

var getHotScript *redis.Script

func init() {
	getHotScript = redis.NewScript(getHotLua)
}

// NewFeedService 创建 Feed 服务。
func NewFeedService(db *gorm.DB, noteService *note.NoteService) *FeedService {
	return &FeedService{
		db:          db,
		noteService: noteService,
	}
}

// FeedItem Feed 列表项。
type FeedItem struct {
	ID        int64     `json:"id"`
	UserID    int64     `json:"user_id"`
	Title     string    `json:"title"`
	Content   string    `json:"content"`
	Images    []string  `json:"images"`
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
		var images []string
		json.Unmarshal([]byte(n.Images), &images)
		results[i] = &FeedItem{
			ID:        n.ID,
			UserID:    n.UserID,
			Title:     n.Title,
			Content:   n.Content,
			Images:    images,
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

	var images []string
	json.Unmarshal([]byte(data["images"]), &images)

	return &FeedItem{
		ID:        id,
		UserID:    userID,
		Title:     data["title"],
		Content:   data["content"],
		Images:    images,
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
		var images []string
		json.Unmarshal([]byte(n.Images), &images)
		results[i] = &FeedItem{
			ID:        n.ID,
			UserID:    n.UserID,
			Title:     n.Title,
			Content:   n.Content,
			Images:    images,
			City:      n.City,
			CreatedAt: n.CreatedAt,
		}
	}
	return results, nil
}

func (s *FeedService) GetHotList(ctx *gin.Context) ([]HotResponse, error) {
	now := time.Now()
	truncated := now.Truncate(time.Minute)
	minuteStr := truncated.Format("200601021504")
	nowMinute := cache.HotMinuteKey(minuteStr)
	hotKey := cache.HotKey(minuteStr)
	keys := make([]string, 0, 62)
	keys = append(keys, nowMinute)
	keys = append(keys, hotKey)
	for i := 0; i < 60; i++ {
		lastTime := truncated.Add(-time.Minute * time.Duration(i))
		keys = append(keys, cache.HotMinuteKey(lastTime.Format("200601021504")))
	}
	result, err := getHotScript.Run(ctx, iredis.Client, keys).Result()
	if err != nil {
		return nil, err
	}
	noteIds, ok := result.([]string)
	if !ok || len(noteIds) == 0 {
		return []HotResponse{}, nil
	}
	details, err := s.noteService.BatchGetNotes(ctx, noteIds)
	if err != nil {
		return nil, err
	}
	hots := make([]HotResponse, 0, 10)
	for _, detail := range details {
		hots = append(hots, HotResponse{
			NoteID: strconv.FormatInt(detail.ID, 10),
			Title:  detail.Title,
		})
	}
	return hots, nil
}

// FollowingFeed 关注流（推拉结合 + K-way 堆归并）。
func (s *FeedService) FollowingFeed(ctx *gin.Context, cursor int64, limit int) ([]*FeedItem, int64, bool, error) {
	claims := middleware.GetClaims(ctx)
	if claims == nil {
		return nil, 0, false, errcode.ErrUnauthorized
	}
	userID := claims.UserID

	// 1. 从收件箱读取已推送的笔记
	pushed := s.readInbox(ctx, userID, cursor, limit)

	// 2. 从每个大 V 各拉取 limit 条
	pulled := s.pullLargeVNotes(ctx, userID, cursor, limit)

	// 3. K-way 堆归并 + 去重
	merged := kWayMerge(limit, pushed, pulled...)

	if len(merged) == 0 {
		return nil, 0, false, nil
	}

	// 4. 批量查笔记详情
	ids := make([]string, len(merged))
	for i, item := range merged {
		ids[i] = item.id
	}
	results := s.batchGetNotes(ctx, ids)

	// 5. 过滤黑名单
	// results = s.filterBlacklisted(ctx, userID, results)

	// 6. 游标 = 最后一条的 score
	hasMore := len(merged) >= limit
	nextCursor := int64(merged[len(merged)-1].score)

	return results, nextCursor, hasMore, nil
}

// readInbox 从用户收件箱读取已推送的笔记（游标分页，score 降序）。
func (s *FeedService) readInbox(ctx context.Context, userID int64, cursor int64, limit int) []scoredID {
	inboxKey := cache.FeedFollowingKey(userID)

	if cursor > 0 {
		results, err := iredis.Client.ZRevRangeByScoreWithScores(ctx, inboxKey, &redis.ZRangeBy{
			Min:   "-inf",
			Max:   fmt.Sprintf("(%d", cursor),
			Count: int64(limit),
		}).Result()
		if err != nil {
			return nil
		}
		return toScoredIDs(results)
	}

	results, err := iredis.Client.ZRevRangeWithScores(ctx, inboxKey, 0, int64(limit-1)).Result()
	if err != nil {
		return nil
	}
	return toScoredIDs(results)
}

// pullLargeVNotes 从每个大 V 各拉取 limit 条（非平均分配）。
func (s *FeedService) pullLargeVNotes(ctx context.Context, userID int64, cursor int64, limit int) [][]scoredID {
	largeVIDs := s.getLargeVFollowees(ctx, userID)

	if len(largeVIDs) == 0 {
		return nil
	}

	pipe := iredis.Client.Pipeline()
	cmds := make([]*redis.ZSliceCmd, len(largeVIDs))
	for i, vid := range largeVIDs {
		authorKey := cache.FeedAuthorKey(vid)
		if cursor > 0 {
			cmds[i] = pipe.ZRevRangeByScoreWithScores(ctx, authorKey, &redis.ZRangeBy{
				Min:   "-inf",
				Max:   fmt.Sprintf("(%d", cursor),
				Count: int64(limit),
			})
		} else {
			cmds[i] = pipe.ZRevRangeWithScores(ctx, authorKey, 0, int64(limit-1))
		}
	}
	pipe.Exec(ctx)

	streams := make([][]scoredID, 0, len(largeVIDs))
	for _, cmd := range cmds {
		results, err := cmd.Result()
		if err == nil && len(results) > 0 {
			streams = append(streams, toScoredIDs(results))
		}
	}
	return streams
}

// getLargeVFollowees 获取用户关注的大 V 列表。
// 优先从 Redis 获取（user:following ZSet + user:count Hash），
// 失败则回源 DB。
func (s *FeedService) getLargeVFollowees(ctx context.Context, userID int64) []int64 {
	// 1. 尝试从 Redis 获取
	ids, err := s.getLargeVFromRedis(ctx, userID)
	if err == nil && len(ids) > 0 {
		return ids
	}

	// 2. 回源 DB
	return s.getLargeVFromDB(ctx, userID)
}

// getLargeVFromRedis 从 Redis 获取大 V 关注列表。
func (s *FeedService) getLargeVFromRedis(ctx context.Context, userID int64) ([]int64, error) {
	followingKey := cache.UserFollowingKey(userID)

	// 获取所有关注的人
	followeeStrs, err := iredis.Client.ZRange(ctx, followingKey, 0, -1).Result()
	if err != nil {
		return nil, err
	}
	if len(followeeStrs) == 0 {
		return nil, nil
	}

	// Pipeline 批量查粉丝数
	pipe := iredis.Client.Pipeline()
	countCmds := make([]*redis.MapStringStringCmd, len(followeeStrs))
	for i, fid := range followeeStrs {
		countCmds[i] = pipe.HGetAll(ctx, cache.UserCountKey(parseID(fid)))
	}
	pipe.Exec(ctx)

	// 过滤 follower_count >= 阈值
	var largeVIDs []int64
	for i, cmd := range countCmds {
		data, err := cmd.Result()
		if err != nil || len(data) == 0 {
			continue
		}
		followerCount, _ := strconv.ParseInt(data["follower_count"], 10, 64)
		if followerCount >= cache.LargeVThreshold {
			id := parseID(followeeStrs[i])
			if id > 0 {
				largeVIDs = append(largeVIDs, id)
			}
		}
	}

	return largeVIDs, nil
}

// getLargeVFromDB 从 DB 获取大 V 关注列表。
func (s *FeedService) getLargeVFromDB(ctx context.Context, userID int64) []int64 {
	var largeVIDs []int64
	s.db.WithContext(ctx).
		Table("t_follow f").
		Joins("JOIN t_user_count uc ON f.followed_id = uc.user_id").
		Where("f.user_id = ? AND f.is_deleted = 0 AND uc.follower_count >= ?", userID, cache.LargeVThreshold).
		Pluck("f.followed_id", &largeVIDs)
	return largeVIDs
}

// scoredID 带分数的 ID。
type scoredID struct {
	id    string
	score float64
}

func toScoredIDs(results []redis.Z) []scoredID {
	out := make([]scoredID, len(results))
	for i, r := range results {
		out[i] = scoredID{id: r.Member.(string), score: r.Score}
	}
	return out
}

// kWayMerge K-way 堆归并，从多个有序流中取前 limit 个最大元素，自动去重。
func kWayMerge(limit int, inbox []scoredID, streams ...[]scoredID) []scoredID {
	h := &scoredHeap{}
	seen := make(map[string]bool)

	if len(inbox) > 0 {
		heap.Push(h, streamItem{scoredID: inbox[0], source: -1, offset: 0})
	}

	for i, stream := range streams {
		if len(stream) > 0 {
			heap.Push(h, streamItem{scoredID: stream[0], source: i, offset: 0})
		}
	}

	var result []scoredID

	for h.Len() > 0 && len(result) < limit {
		item := heap.Pop(h).(streamItem)

		if !seen[item.id] {
			seen[item.id] = true
			result = append(result, item.scoredID)
		}

		if item.source == -1 {
			if item.offset+1 < len(inbox) {
				heap.Push(h, streamItem{
					scoredID: inbox[item.offset+1],
					source:   -1,
					offset:   item.offset + 1,
				})
			}
		} else {
			stream := streams[item.source]
			if item.offset+1 < len(stream) {
				heap.Push(h, streamItem{
					scoredID: stream[item.offset+1],
					source:   item.source,
					offset:   item.offset + 1,
				})
			}
		}
	}

	return result
}

// streamItem 堆元素。
type streamItem struct {
	scoredID
	source int
	offset int
}

// scoredHeap 最大堆（按 score 降序）。
type scoredHeap []streamItem

func (h scoredHeap) Len() int            { return len(h) }
func (h scoredHeap) Less(i, j int) bool  { return h[i].score > h[j].score }
func (h scoredHeap) Swap(i, j int)       { h[i], h[j] = h[j], h[i] }
func (h *scoredHeap) Push(x interface{}) { *h = append(*h, x.(streamItem)) }
func (h *scoredHeap) Pop() interface{} {
	old := *h
	n := len(old)
	item := old[n-1]
	*h = old[:n-1]
	return item
}

// filterBlacklisted 过滤黑名单用户的笔记。
func (s *FeedService) filterBlacklisted(ctx context.Context, userID int64, items []*FeedItem) []*FeedItem {
	blockKey := cache.UserBlockingKey(userID)
	blocked, err := iredis.Client.SMembers(ctx, blockKey).Result()
	if err != nil || len(blocked) == 0 {
		return items
	}

	blockedSet := make(map[string]bool, len(blocked))
	for _, b := range blocked {
		blockedSet[b] = true
	}

	filtered := make([]*FeedItem, 0, len(items))
	for _, item := range items {
		if !blockedSet[strconv.FormatInt(item.UserID, 10)] {
			filtered = append(filtered, item)
		}
	}
	return filtered
}
