# 关注流（Following Feed）Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** 实现关注流接口，用户可以看到关注的人发布的笔记，采用推拉结合策略。

**Architecture:** 小 V 笔记通过 MQ 推送到 `feed:following:{uid}` ZSet；大 V 笔记读时从 `feed:author:{v_uid}` ZSet 拉取。接口合并两路数据，去重排序后游标分页返回。

**Tech Stack:** Go, Gin, Redis ZSet, GORM

---

## 数据流

```
笔记发布 → timeline_consumer
  ├─ 小 V（粉丝 ≤ 1000）→ ZADD feed:following:{每个粉丝}  （推送）
  └─ 大 V（粉丝 > 1000）→ ZADD feed:author:{大V}           （存储，读时拉取）

用户刷关注流 → GET /api/feed/following
  ├─ ZREVRANGEBYSCORE feed:following:{uid}     （已推送的笔记，游标分页）
  ├─ 查出关注的大 V 列表（DB + 缓存）
  ├─ Pipeline ZREVRANGE feed:author:{每个大V}  （每个大V各拉 limit 条）
  ├─ K-way 堆归并排序，去重，取前 limit 条
  ├─ 过滤黑名单
  └─ 游标 = 最后一条的 score，返回
```

## File Map

| 文件 | 操作 | 职责 |
|------|------|------|
| `internal/pkg/cache/key.go` | Modify | 新增 `FeedFollowingKey`、`FeedAuthorKey` 函数 |
| `internal/feed/service.go` | Modify | 新增 `FollowingFeed` 方法 |
| `internal/feed/handler.go` | Modify | 新增 `FollowingFeed` handler |
| `internal/http/router.go` | Modify | 注册路由 |

---

### Task 1: 缓存 Key 函数

**Files:**
- Modify: `internal/pkg/cache/key.go`

- [ ] **Step 1: 添加 FeedFollowingKey + FeedAuthorKey**

在 `cache/key.go` 的 Feed 相关区域添加：

```go
// FeedFollowingKey 用户关注流 ZSet key。
// 格式：feed:following:{user_id}
// 存储小 V 推送的笔记，score = 发布时间戳（UnixMicro），member = note_id。
func FeedFollowingKey(userID int64) string {
	return fmt.Sprintf("feed:following:%d", userID)
}

// FeedAuthorKey 作者笔记 ZSet key（大 V 专用）。
// 格式：feed:author:{user_id}
// 存储大 V 发布的笔记，读时拉取。
func FeedAuthorKey(userID int64) string {
	return fmt.Sprintf("feed:author:%d", userID)
}
```

- [ ] **Step 2: 编译验证**

Run: `go build ./...`
Expected: 无报错

---

### Task 2: Service 层 — FollowingFeed 方法

**Files:**
- Modify: `internal/feed/service.go`

- [ ] **Step 1: 在 service.go 末尾添加 FollowingFeed 方法**

```go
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
	merged := kWayMerge(limit, pushed, pulled)

	if len(merged) == 0 {
		return nil, 0, false, nil
	}

	// 4. 批量查笔记详情
	ids := make([]string, len(merged))
	for i, s := range merged {
		ids[i] = s.id
	}
	results := s.batchGetNotes(ctx, ids)

	// 5. 过滤黑名单
	results = s.filterBlacklisted(ctx, userID, results)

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
	var largeVIDs []int64
	s.db.WithContext(ctx).
		Table("t_follow f").
		Joins("JOIN t_user_count uc ON f.followed_id = uc.user_id").
		Where("f.user_id = ? AND f.is_deleted = 0 AND uc.follower_count >= ?", userID, cache.LargeVThreshold).
		Pluck("f.followed_id", &largeVIDs)

	if len(largeVIDs) == 0 {
		return nil
	}

	// Pipeline：每个大 V 各拉 limit 条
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
	// 用 container/heap 实现最大堆
	h := &scoredHeap{}
	seen := make(map[string]bool)

	// 将收件箱数据加入（作为一路流）
	if len(inbox) > 0 {
		heap.Push(h, streamItem{scoredID: inbox[0], source: -1, offset: 0})
	}

	// 将每个大 V 的数据加入
	for i, stream := range streams {
		if len(stream) > 0 {
			heap.Push(h, streamItem{scoredID: stream[0], source: i, offset: 0})
		}
	}

	var result []scoredID

	for h.Len() > 0 && len(result) < limit {
		item := heap.Pop(h).(streamItem)

		// 去重
		if !seen[item.id] {
			seen[item.id] = true
			result = append(result, item.scoredID)
		}

		// 从同一来源取下一个元素
		if item.source == -1 {
			// 来自收件箱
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

// streamItem 堆元素，记录来源流和偏移。
type streamItem struct {
	scoredID
	source int // -1 表示收件箱，>=0 表示大 V 索引
	offset int // 在来源流中的位置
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
```

需要在 service.go 的 import 中添加：
- `"container/heap"`
- `"redbook/internal/middleware"`

- [ ] **Step 2: 编译验证**

Run: `go build ./...`
Expected: 无报错

---

### Task 3: Handler 层

**Files:**
- Modify: `internal/feed/handler.go`

- [ ] **Step 1: 添加 FollowingFeed handler**

在 handler.go 末尾添加：

```go
// FollowingFeed 关注流。
//
//	GET /api/feed/following?cursor=0&limit=20
//	Header: Authorization: Bearer <access_token>
func (h *FeedHandler) FollowingFeed(c *gin.Context) {
	cursor, _ := strconv.ParseInt(c.DefaultQuery("cursor", "0"), 10, 64)
	limit, _ := strconv.Atoi(c.DefaultQuery("limit", "20"))
	if limit <= 0 || limit > 50 {
		limit = 20
	}

	items, nextCursor, hasMore, err := h.service.FollowingFeed(c, cursor, limit)
	if err != nil {
		if e, ok := err.(*errcode.Error); ok {
			response.Error(c, e)
		} else {
			response.Error(c, errcode.ErrInternal)
		}
		return
	}

	response.CursorPaginated(c, items, nextCursor, hasMore)
}
```

- [ ] **Step 2: 编译验证**

Run: `go build ./...`
Expected: 无报错

---

### Task 4: 注册路由

**Files:**
- Modify: `internal/http/router.go`

- [ ] **Step 1: 在 feed 路由组中添加关注流路由**

```go
feedAuth := r.Group("/api/feed", middleware.Auth())
{
    feedAuth.GET("/following", feedHandler.FollowingFeed) // 关注流
}
```

- [ ] **Step 2: 编译验证**

Run: `go build ./...`
Expected: 无报错

- [ ] **Step 3: 提交**

```bash
git add internal/pkg/cache/key.go internal/feed/service.go internal/feed/handler.go internal/http/router.go
git commit -m "feat: implement following feed with push-pull strategy"
```

---

## 验证方式

```bash
# 登录获取 token
curl -X POST http://localhost:8080/api/user/login \
  -H "Content-Type: application/json" \
  -d '{"phone":"13800138000","password":"123456"}'

# 获取关注流
curl -X GET "http://localhost:8080/api/feed/following?cursor=0&limit=10" \
  -H "Authorization: Bearer <token>"
```
