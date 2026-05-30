# Social Follow Module Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** 实现完整的社交关注模块，包括关注/取关、关注状态查询、关注列表、粉丝列表、拉黑/解除拉黑，支持高并发场景。

**Architecture:** 采用与点赞模块一致的模式：Redis ZSet 存储关注关系 + Lua 脚本保证原子性 + MQ 异步持久化到 MySQL + 直接发 MQ 失败兜底写本地消息表。用户计数通过 `user:count:{id}` Hash 管理，定时同步到 DB。

**Tech Stack:** Gin, GORM, MySQL, Redis (ZSet + Hash + Lua), RocketMQ, singleflight

---

## Data Structures

### Redis Key 设计

| Key | 类型 | 说明 | TTL |
|-----|------|------|-----|
| `user:following:{uid}` | ZSet | 我关注的人（score=时间戳，member=目标uid） | 永不过期 |
| `user:followers:{uid}` | ZSet | 我的粉丝（score=时间戳，member=粉丝uid） | 永不过期 |
| `user:count:{uid}` | Hash | 用户计数（follower_count, following_count） | 持久 |
| `user:blocking:{uid}` | ZSet | 我拉黑的人（score=时间戳，member=目标uid） | 永不过期 |

### Lua 脚本

| 脚本 | KEYS | ARGV | 功能 |
|------|------|------|------|
| `follow_save.lua` | [1] user:following:{me}, [2] user:followers:{target}, [3] user:count:{me}, [4] user:count:{target} | [1]=target_uid, [2]=my_uid, [3]=timestamp | 原子关注 + 计数更新 |
| `follow_remove.lua` | [1] user:following:{me}, [2] user:followers:{target}, [3] user:count:{me}, [4] user:count:{target} | [1]=target_uid, [2]=my_uid | 原子取关 + 计数更新 |

### MQ Topic

| Topic | Action | Consumer 行为 |
|-------|--------|---------------|
| `redbook-social_follow` | `follow:add` | INSERT IGNORE INTO t_follow |
| `redbook-social_follow` | `follow:remove` | UPDATE t_follow SET is_deleted=1 |

---

## File Map

| 文件 | 操作 | 职责 |
|------|------|------|
| `scripts/lua/follow_save.lua` | Create | 关注原子操作 Lua 脚本 |
| `scripts/lua/follow_remove.lua` | Create | 取关原子操作 Lua 脚本 |
| `internal/pkg/cache/key.go` | Modify | 新增关注相关 Redis key 函数 |
| `internal/social/dto.go` | Modify | 完善 DTO 定义 |
| `internal/social/repo.go` | Modify | 实现数据访问层 |
| `internal/social/service.go` | Modify | 实现业务逻辑层 |
| `internal/social/handler.go` | Modify | 实现 HTTP 处理层 |
| `internal/mq/consumer/follow_consumer.go` | Create | 关注 MQ 消费者 |
| `internal/http/router.go` | Modify | 注册社交模块路由 |
| `cmd/server/main.go` | Modify | 启动 FollowConsumer |

---

### Task 1: Redis Key 函数

**Files:**
- Modify: `internal/pkg/cache/key.go`

- [ ] **Step 1: 添加关注相关的 key 函数**

在 `cache/key.go` 的用户相关 key 区域末尾添加：

```go
// UserFollowingKey 用户关注列表 ZSet key。
// 格式：user:following:{user_id}
// score = 关注时间戳，member = 被关注者 ID
// 永不过期。
func UserFollowingKey(userID int64) string {
	return fmt.Sprintf("user:following:%d", userID)
}

// UserFollowersKey 用户粉丝列表 ZSet key。
// 格式：user:followers:{user_id}
// score = 关注时间戳，member = 粉丝 ID
// 永不过期。
func UserFollowersKey(userID int64) string {
	return fmt.Sprintf("user:followers:%d", userID)
}

// UserBlockingKey 用户黑名单 ZSet key。
// 格式：user:blocking:{user_id}
// score = 拉黑时间戳，member = 被拉黑者 ID
// 永不过期。
func UserBlockingKey(userID int64) string {
	return fmt.Sprintf("user:blocking:%d", userID)
}
```

- [ ] **Step 2: 编译验证**

Run: `go build ./...`
Expected: 无报错

---

### Task 2: Lua 脚本 — 关注

**Files:**
- Create: `scripts/lua/follow_save.lua`

- [ ] **Step 1: 创建关注 Lua 脚本**

```bash
cat > /home/lhk/open_source/redbook/scripts/lua/follow_save.lua << 'EOF'
-- 关注 Lua 脚本：原子性写入两个 ZSet + 更新双方计数
-- KEYS[1] = user:following:{my_uid}     我的关注列表
-- KEYS[2] = user:followers:{target_uid}  对方的粉丝列表
-- KEYS[3] = user:count:{my_uid}          我的计数 Hash
-- KEYS[4] = user:count:{target_uid}      对方的计数 Hash
-- ARGV[1] = target_uid（被关注者 ID）
-- ARGV[2] = my_uid（关注者 ID）
-- ARGV[3] = timestamp
-- 返回：1=成功  0=已关注（幂等）

local my_following = KEYS[1]
local target_followers = KEYS[2]
local my_count = KEYS[3]
local target_count = KEYS[4]
local target_uid = ARGV[1]
local my_uid = ARGV[2]
local ts = ARGV[3]

-- 已关注则直接返回（幂等）
if redis.call('ZSCORE', my_following, target_uid) then
    return 0
end

-- 写入我的关注列表
redis.call('ZADD', my_following, ts, target_uid)

-- 写入对方的粉丝列表
redis.call('ZADD', target_followers, ts, my_uid)

-- 我的关注数 +1
redis.call('HINCRBY', my_count, 'following_count', 1)

-- 对方的粉丝数 +1
redis.call('HINCRBY', target_count, 'follower_count', 1)

return 1
EOF
```

- [ ] **Step 2: 验证文件创建**

Run: `cat scripts/lua/follow_save.lua | head -5`
Expected: 看到 Lua 脚本内容

---

### Task 3: Lua 脚本 — 取关

**Files:**
- Create: `scripts/lua/follow_remove.lua`

- [ ] **Step 1: 创建取关 Lua 脚本**

```bash
cat > /home/lhk/open_source/redbook/scripts/lua/follow_remove.lua << 'EOF'
-- 取关 Lua 脚本：原子性从两个 ZSet 中移除 + 更新双方计数
-- KEYS[1] = user:following:{my_uid}     我的关注列表
-- KEYS[2] = user:followers:{target_uid}  对方的粉丝列表
-- KEYS[3] = user:count:{my_uid}          我的计数 Hash
-- KEYS[4] = user:count:{target_uid}      对方的计数 Hash
-- ARGV[1] = target_uid（被关注者 ID）
-- ARGV[2] = my_uid（关注者 ID）
-- 返回：1=成功  0=未关注过（幂等）

local my_following = KEYS[1]
local target_followers = KEYS[2]
local my_count = KEYS[3]
local target_count = KEYS[4]
local target_uid = ARGV[1]
local my_uid = ARGV[2]

-- 未关注过则直接返回（幂等）
if not redis.call('ZSCORE', my_following, target_uid) then
    return 0
end

-- 从我的关注列表中移除
redis.call('ZREM', my_following, target_uid)

-- 从对方的粉丝列表中移除
redis.call('ZREM', target_followers, my_uid)

-- 我的关注数 -1（不低于 0）
redis.call('HINCRBY', my_count, 'following_count', -1)
if tonumber(redis.call('HGET', my_count, 'following_count')) < 0 then
    redis.call('HSET', my_count, 'following_count', 0)
end

-- 对方的粉丝数 -1（不低于 0）
redis.call('HINCRBY', target_count, 'follower_count', -1)
if tonumber(redis.call('HGET', target_count, 'follower_count')) < 0 then
    redis.call('HSET', target_count, 'follower_count', 0)
end

return 1
EOF
```

- [ ] **Step 2: 验证文件创建**

Run: `cat scripts/lua/follow_remove.lua | head -5`
Expected: 看到 Lua 脚本内容

---

### Task 4: DTO 完善

**Files:**
- Modify: `internal/social/dto.go`

- [ ] **Step 1: 重写 dto.go**

```go
package social

// FollowRequest 关注/取关请求。
type FollowRequest struct {
	TargetID int64 `json:"target_id" binding:"required"`          // 目标用户 ID
	Action   int8  `json:"action"    binding:"required,oneof=1 2"` // 1关注 2取关
}

// FollowResponse 关注/取关响应。
type FollowResponse struct {
	TargetID       int64 `json:"target_id"`
	Action         int8  `json:"action"`          // 1关注 2取关
	FollowingCount int64 `json:"following_count"`  // 我的最新关注数
	FollowerCount  int64 `json:"follower_count"`   // 对方最新粉丝数
}

// FollowStatusResponse 关注状态查询。
type FollowStatusResponse struct {
	TargetUserID int64 `json:"target_user_id"`
	IsFollowing  bool  `json:"is_following"`  // 我是否关注 ta
	IsFollowedBy bool  `json:"is_followed_by"` // ta 是否关注我
	IsMutual     bool  `json:"is_mutual"`     // 是否互关
}

// BlacklistRequest 拉黑/解除拉黑请求。
type BlacklistRequest struct {
	TargetID int64 `json:"target_id" binding:"required"`          // 目标用户 ID
	Action   int8  `json:"action"    binding:"required,oneof=1 2"` // 1拉黑 2解除
}

// BlacklistResponse 拉黑/解除响应。
type BlacklistResponse struct {
	TargetID int64 `json:"target_id"`
	Action   int8  `json:"action"` // 1拉黑 2解除
}

// FollowListResponse 关注/粉丝列表项。
type FollowListResponse struct {
	UserID   int64  `json:"user_id"`
	UID      string `json:"uid"`
	Nickname string `json:"nickname"`
	Avatar   string `json:"avatar"`
	Bio      string `json:"bio"`
}
```

- [ ] **Step 2: 编译验证**

Run: `go build ./internal/social/...`
Expected: 无报错

---

### Task 5: Repo 层

**Files:**
- Modify: `internal/social/repo.go`

- [ ] **Step 1: 实现 SocialRepository 所有方法**

```go
package social

import (
	"context"
	"errors"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type SocialRepository struct {
	db *gorm.DB
}

func NewSocialRepository(db *gorm.DB) *SocialRepository {
	return &SocialRepository{db: db}
}

// CreateFollow 插入关注记录（INSERT IGNORE，唯一索引兜底幂等）。
func (r *SocialRepository) CreateFollow(ctx context.Context, follow *Follow) error {
	return r.db.WithContext(ctx).
		Clauses(clause.OnConflict{DoNothing: true}).
		Create(follow).Error
}

// UpdateFollowDeleted 逻辑删除关注记录。
func (r *SocialRepository) UpdateFollowDeleted(ctx context.Context, userID, followedID int64) error {
	return r.db.WithContext(ctx).
		Model(&Follow{}).
		Where("user_id = ? AND followed_id = ? AND is_deleted = 0", userID, followedID).
		Update("is_deleted", 1).Error
}

// QueryFollow 查询关注记录（未删除的）。
func (r *SocialRepository) QueryFollow(ctx context.Context, userID, followedID int64) (*Follow, error) {
	var follow Follow
	err := r.db.WithContext(ctx).
		Where("user_id = ? AND followed_id = ? AND is_deleted = 0", userID, followedID).
		First(&follow).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &follow, nil
}

// QueryFollowingList 查询关注列表（游标分页）。
func (r *SocialRepository) QueryFollowingList(ctx context.Context, userID int64, cursor int64, limit int) ([]Follow, error) {
	var follows []Follow
	q := r.db.WithContext(ctx).
		Where("user_id = ? AND is_deleted = 0", userID).
		Order("id DESC").
		Limit(limit + 1) // 多取一条判断 has_more

	if cursor > 0 {
		q = q.Where("id < ?", cursor)
	}

	if err := q.Find(&follows).Error; err != nil {
		return nil, err
	}
	return follows, nil
}

// QueryFollowerList 查询粉丝列表（游标分页）。
func (r *SocialRepository) QueryFollowerList(ctx context.Context, userID int64, cursor int64, limit int) ([]Follow, error) {
	var follows []Follow
	q := r.db.WithContext(ctx).
		Where("followed_id = ? AND is_deleted = 0", userID).
		Order("id DESC").
		Limit(limit + 1)

	if cursor > 0 {
		q = q.Where("id < ?", cursor)
	}

	if err := q.Find(&follows).Error; err != nil {
		return nil, err
	}
	return follows, nil
}

// CreateBlacklist 插入黑名单记录（INSERT IGNORE）。
func (r *SocialRepository) CreateBlacklist(ctx context.Context, bl *Blacklist) error {
	return r.db.WithContext(ctx).
		Clauses(clause.OnConflict{DoNothing: true}).
		Create(bl).Error
}

// UpdateBlacklistDeleted 逻辑删除黑名单记录。
func (r *SocialRepository) UpdateBlacklistDeleted(ctx context.Context, userID, blockedID int64) error {
	return r.db.WithContext(ctx).
		Model(&Blacklist{}).
		Where("user_id = ? AND blocked_id = ? AND is_deleted = 0", userID, blockedID).
		Update("is_deleted", 1).Error
}

// QueryBlacklist 查询黑名单记录（未删除的）。
func (r *SocialRepository) QueryBlacklist(ctx context.Context, userID, blockedID int64) (*Blacklist, error) {
	var bl Blacklist
	err := r.db.WithContext(ctx).
		Where("user_id = ? AND blocked_id = ? AND is_deleted = 0", userID, blockedID).
		First(&bl).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &bl, nil
}

// QueryUserCount 查询用户计数。
func (r *SocialRepository) QueryUserCount(ctx context.Context, userID int64) (*UserCount, error) {
	var uc UserCount
	err := r.db.WithContext(ctx).Where("user_id = ?", userID).First(&uc).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return &UserCount{UserID: userID}, nil
	}
	if err != nil {
		return nil, err
	}
	return &uc, nil
}
```

注意：`UserCount` 定义在 `user` 包中。这里需要在 `social` 包中定义一个本地的 `UserCount` 结构体，或者从 user 包导入。由于模块边界原则，social 包不应依赖 user 包，所以需要在 social 包中定义一个本地结构体。

在 `social/entity.go` 中追加：

```go
// UserCount 用户计数（本地定义，避免跨模块依赖）。
type UserCount struct {
	UserID         int64 `gorm:"column:user_id;primaryKey"`
	NoteCount      uint  `gorm:"column:note_count;default:0"`
	FollowerCount  uint  `gorm:"column:follower_count;default:0"`
	FollowingCount uint  `gorm:"column:following_count;default:0"`
	LikedCount     uint  `gorm:"column:liked_count;default:0"`
	CollectedCount uint  `gorm:"column:collected_count;default:0"`
}

func (UserCount) TableName() string {
	return "t_user_count"
}
```

- [ ] **Step 2: 编译验证**

Run: `go build ./internal/social/...`
Expected: 无报错

---

### Task 6: Service 层 — Follow/Unfollow

**Files:**
- Modify: `internal/social/service.go`

- [ ] **Step 1: 实现 SocialService 核心结构和 Follow 方法**

```go
package social

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"os"
	"strconv"
	"time"

	"redbook/internal/middleware"
	"redbook/internal/mq"
	"redbook/internal/mq/producer"
	"redbook/internal/pkg/cache"
	"redbook/internal/pkg/errcode"
	iredis "redbook/internal/pkg/redis"
	"redbook/internal/pkg/snowflake"

	"github.com/gin-gonic/gin"
	"github.com/redis/go-redis/v9"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

var (
	followSaveScript   *redis.Script
	followRemoveScript *redis.Script
)

const (
	mqSendMaxRetries = 3
	followTopic      = "redbook-social_follow"
)

func init() {
	base := "scripts/lua"
	saveBytes, err := os.ReadFile(base + "/follow_save.lua")
	if err != nil {
		panic("load follow_save.lua failed: " + err.Error())
	}
	removeBytes, err := os.ReadFile(base + "/follow_remove.lua")
	if err != nil {
		panic("load follow_remove.lua failed: " + err.Error())
	}
	followSaveScript = redis.NewScript(string(saveBytes))
	followRemoveScript = redis.NewScript(string(removeBytes))
}

type SocialService struct {
	db   *gorm.DB
	repo *SocialRepository
	prod producer.Producer
}

func NewSocialService(db *gorm.DB, repo *SocialRepository, prod producer.Producer) *SocialService {
	return &SocialService{db: db, repo: repo, prod: prod}
}

// Follow 关注/取关。
func (s *SocialService) Follow(ctx *gin.Context, req *FollowRequest) (*FollowResponse, error) {
	claims := middleware.GetClaims(ctx)
	if claims == nil {
		return nil, errcode.ErrUnauthorized
	}
	myUserID := claims.UserID

	if myUserID == req.TargetID {
		return nil, errcode.ErrCannotFollowSelf
	}

	switch req.Action {
	case 1:
		return s.follow(ctx, myUserID, req.TargetID)
	case 2:
		return s.unfollow(ctx, myUserID, req.TargetID)
	default:
		return nil, errcode.ErrInvalidParam
	}
}

func (s *SocialService) follow(ctx *gin.Context, myUserID, targetUserID int64) (*FollowResponse, error) {
	myFollowingKey := cache.UserFollowingKey(myUserID)
	targetFollowersKey := cache.UserFollowersKey(targetUserID)
	myCountKey := cache.UserCountKey(myUserID)
	targetCountKey := cache.UserCountKey(targetUserID)

	result, err := followSaveScript.Run(ctx, iredis.Client,
		[]string{myFollowingKey, targetFollowersKey, myCountKey, targetCountKey},
		targetUserID, myUserID, time.Now().UnixMicro(),
	).Int64()
	if err != nil {
		return nil, errcode.ErrRedis
	}

	// 异步持久化
	s.sendFollowMsg(ctx, "follow:add", myUserID, targetUserID)

	// 读取最新计数
	myCount := s.getUserCount(ctx, myUserID)
	targetCount := s.getUserCount(ctx, targetUserID)

	_ = result // 0=已关注（幂等），1=新关注

	return &FollowResponse{
		TargetID:       targetUserID,
		Action:         1,
		FollowingCount: myCount,
		FollowerCount:  targetCount,
	}, nil
}

func (s *SocialService) unfollow(ctx *gin.Context, myUserID, targetUserID int64) (*FollowResponse, error) {
	myFollowingKey := cache.UserFollowingKey(myUserID)
	targetFollowersKey := cache.UserFollowersKey(targetUserID)
	myCountKey := cache.UserCountKey(myUserID)
	targetCountKey := cache.UserCountKey(targetUserID)

	result, err := followRemoveScript.Run(ctx, iredis.Client,
		[]string{myFollowingKey, targetFollowersKey, myCountKey, targetCountKey},
		targetUserID, myUserID,
	).Int64()
	if err != nil {
		return nil, errcode.ErrRedis
	}

	s.sendFollowMsg(ctx, "follow:remove", myUserID, targetUserID)

	myCount := s.getUserCount(ctx, myUserID)
	targetCount := s.getUserCount(ctx, targetUserID)

	_ = result

	return &FollowResponse{
		TargetID:       targetUserID,
		Action:         2,
		FollowingCount: myCount,
		FollowerCount:  targetCount,
	}, nil
}

// getUserCount 从 Redis 获取用户关注数。
func (s *SocialService) getUserCount(ctx context.Context, userID int64) int64 {
	countKey := cache.UserCountKey(userID)
	val, err := iredis.Client.HGet(ctx, countKey, "following_count").Result()
	if err != nil {
		return 0
	}
	n, _ := strconv.ParseInt(val, 10, 64)
	return n
}

// sendFollowMsg 发送关注消息到 MQ。
func (s *SocialService) sendFollowMsg(ctx context.Context, action string, userID, targetID int64) {
	payload, _ := json.Marshal(map[string]interface{}{
		"action":    action,
		"user_id":   userID,
		"target_id": targetID,
	})
	key := fmt.Sprintf("follow:%d:%d", userID, targetID)

	for i := 0; i < mqSendMaxRetries; i++ {
		if err := s.prod.Send(ctx, followTopic, key, string(payload)); err == nil {
			return
		}
	}

	log.Printf("[SocialService] MQ send failed after %d retries, fallback to local message: %s", mqSendMaxRetries, key)
	msg := &mq.LocalMessage{
		ID:          snowflake.GenID(),
		Topic:       followTopic,
		Key:         key,
		Payload:     string(payload),
		Status:      mq.MsgStatusPending,
		NextRetryAt: time.Now(),
	}
	if err := s.db.WithContext(ctx).Clauses(clause.OnConflict{DoNothing: true}).Create(msg).Error; err != nil {
		log.Printf("[SocialService] fallback local message failed: %v", err)
	}
}
```

- [ ] **Step 2: 编译验证**

Run: `go build ./internal/social/...`
Expected: 无报错

---

### Task 7: Service 层 — GetFollowStatus

**Files:**
- Modify: `internal/social/service.go`

- [ ] **Step 1: 在 service.go 中追加 GetFollowStatus 方法**

```go
// GetFollowStatus 查询当前用户与目标用户之间的关注状态。
func (s *SocialService) GetFollowStatus(ctx *gin.Context, targetUserID int64) (*FollowStatusResponse, error) {
	claims := middleware.GetClaims(ctx)
	if claims == nil {
		return nil, errcode.ErrUnauthorized
	}
	myUserID := claims.UserID

	if myUserID == targetUserID {
		return &FollowStatusResponse{
			TargetUserID: targetUserID,
			IsFollowing:  false,
			IsFollowedBy: false,
			IsMutual:     false,
		}, nil
	}

	// 用 Redis ZSCORE 快速判断
	myFollowingKey := cache.UserFollowingKey(myUserID)
	targetFollowingKey := cache.UserFollowingKey(targetUserID)

	pipe := iredis.Client.Pipeline()
	myToTarget := pipe.ZScore(ctx, myFollowingKey, fmt.Sprintf("%d", targetUserID))
	targetToMe := pipe.ZScore(ctx, targetFollowingKey, fmt.Sprintf("%d", myUserID))
	pipe.Exec(ctx)

	isFollowing := false
	if score, err := myToTarget.Result(); err == nil && score > 0 {
		isFollowing = true
	}
	isFollowedBy := false
	if score, err := targetToMe.Result(); err == nil && score > 0 {
		isFollowedBy = true
	}

	return &FollowStatusResponse{
		TargetUserID: targetUserID,
		IsFollowing:  isFollowing,
		IsFollowedBy: isFollowedBy,
		IsMutual:     isFollowing && isFollowedBy,
	}, nil
}
```

- [ ] **Step 2: 编译验证**

Run: `go build ./internal/social/...`
Expected: 无报错

---

### Task 8: Service 层 — FollowingList / FollowerList

**Files:**
- Modify: `internal/social/service.go`

- [ ] **Step 1: 在 service.go 中追加列表查询方法**

```go
// GetFollowingList 查询关注列表（游标分页）。
func (s *SocialService) GetFollowingList(ctx *gin.Context, targetUserID int64, cursor int64, limit int) ([]*FollowListResponse, int64, bool, error) {
	follows, err := s.repo.QueryFollowingList(ctx, targetUserID, cursor, limit)
	if err != nil {
		return nil, 0, false, errcode.ErrDB
	}

	hasMore := len(follows) > limit
	if hasMore {
		follows = follows[:limit]
	}

	// 提取被关注者 ID，批量查询用户信息
	userIDs := make([]int64, len(follows))
	for i, f := range follows {
		userIDs[i] = f.FollowedID
	}

	users := s.batchGetUsers(ctx, userIDs)

	var nextCursor int64
	if len(follows) > 0 {
		nextCursor = follows[len(follows)-1].ID
	}

	return users, nextCursor, hasMore, nil
}

// GetFollowerList 查询粉丝列表（游标分页）。
func (s *SocialService) GetFollowerList(ctx *gin.Context, targetUserID int64, cursor int64, limit int) ([]*FollowListResponse, int64, bool, error) {
	follows, err := s.repo.QueryFollowerList(ctx, targetUserID, cursor, limit)
	if err != nil {
		return nil, 0, false, errcode.ErrDB
	}

	hasMore := len(follows) > limit
	if hasMore {
		follows = follows[:limit]
	}

	userIDs := make([]int64, len(follows))
	for i, f := range follows {
		userIDs[i] = f.UserID
	}

	users := s.batchGetUsers(ctx, userIDs)

	var nextCursor int64
	if len(follows) > 0 {
		nextCursor = follows[len(follows)-1].ID
	}

	return users, nextCursor, hasMore, nil
}

// batchGetUsers 批量查询用户公开信息（从 user:profile 缓存）。
func (s *SocialService) batchGetUsers(ctx context.Context, userIDs []int64) []*FollowListResponse {
	if len(userIDs) == 0 {
		return nil
	}

	pipe := iredis.Client.Pipeline()
	cmds := make([]*redis.MapStringStringCmd, len(userIDs))
	for i, uid := range userIDs {
		cmds[i] = pipe.HGetAll(ctx, cache.UserKey(uid))
	}
	pipe.Exec(ctx)

	results := make([]*FollowListResponse, 0, len(userIDs))
	for i, cmd := range cmds {
		data, err := cmd.Result()
		if err != nil || len(data) == 0 {
			continue
		}
		results = append(results, &FollowListResponse{
			UserID:   userIDs[i],
			UID:      data["uid"],
			Nickname: data["nickname"],
			Avatar:   data["avatar"],
			Bio:      data["bio"],
		})
	}
	return results
}
```

- [ ] **Step 2: 编译验证**

Run: `go build ./internal/social/...`
Expected: 无报错

---

### Task 9: Service 层 — Block/Unblock

**Files:**
- Modify: `internal/social/service.go`

- [ ] **Step 1: 在 service.go 中追加拉黑方法**

```go
// Block 拉黑/解除拉黑。
func (s *SocialService) Block(ctx *gin.Context, req *BlacklistRequest) (*BlacklistResponse, error) {
	claims := middleware.GetClaims(ctx)
	if claims == nil {
		return nil, errcode.ErrUnauthorized
	}
	myUserID := claims.UserID

	if myUserID == req.TargetID {
		return nil, errcode.ErrCannotBlockSelf
	}

	switch req.Action {
	case 1:
		return s.block(ctx, myUserID, req.TargetID)
	case 2:
		return s.unblock(ctx, myUserID, req.TargetID)
	default:
		return nil, errcode.ErrInvalidParam
	}
}

func (s *SocialService) block(ctx *gin.Context, myUserID, targetUserID int64) (*BlacklistResponse, error) {
	// 检查是否已拉黑
	existing, err := s.repo.QueryBlacklist(ctx, myUserID, targetUserID)
	if err != nil {
		return nil, errcode.ErrDB
	}
	if existing != nil {
		return nil, errcode.ErrAlreadyBlocked
	}

	bl := &Blacklist{
		ID:        snowflake.GenID(),
		UserID:    myUserID,
		BlockedID: targetUserID,
	}
	if err := s.repo.CreateBlacklist(ctx, bl); err != nil {
		return nil, errcode.ErrDB
	}

	// 写入 Redis 黑名单 ZSet
	blockingKey := cache.UserBlockingKey(myUserID)
	iredis.Client.ZAdd(ctx, blockingKey, redis.Z{
		Score:  float64(time.Now().UnixMicro()),
		Member: targetUserID,
	})

	return &BlacklistResponse{
		TargetID: targetUserID,
		Action:   1,
	}, nil
}

func (s *SocialService) unblock(ctx *gin.Context, myUserID, targetUserID int64) (*BlacklistResponse, error) {
	existing, err := s.repo.QueryBlacklist(ctx, myUserID, targetUserID)
	if err != nil {
		return nil, errcode.ErrDB
	}
	if existing == nil {
		return nil, errcode.ErrNotBlocked
	}

	if err := s.repo.UpdateBlacklistDeleted(ctx, myUserID, targetUserID); err != nil {
		return nil, errcode.ErrDB
	}

	// 从 Redis 黑名单 ZSet 中移除
	blockingKey := cache.UserBlockingKey(myUserID)
	iredis.Client.ZRem(ctx, blockingKey, targetUserID)

	return &BlacklistResponse{
		TargetID: targetUserID,
		Action:   2,
	}, nil
}
```

- [ ] **Step 2: 编译验证**

Run: `go build ./internal/social/...`
Expected: 无报错

---

### Task 10: Handler 层

**Files:**
- Modify: `internal/social/handler.go`

- [ ] **Step 1: 实现所有 handler 方法**

```go
package social

import (
	"strconv"

	"redbook/internal/middleware"
	"redbook/internal/pkg/errcode"
	"redbook/internal/pkg/response"

	"github.com/gin-gonic/gin"
)

type SocialHandler struct {
	service *SocialService
}

func NewSocialHandler(service *SocialService) *SocialHandler {
	return &SocialHandler{service: service}
}

// Follow 关注/取关。
//
//	POST /api/user/:uid/follow
//	Header: Authorization: Bearer <access_token>
//	Body: { "action": 1 }  // 1关注 2取关
func (h *SocialHandler) Follow(c *gin.Context) {
	targetUID := c.Param("uid")
	targetUserID, err := strconv.ParseInt(targetUID, 10, 64)
	if err != nil {
		response.ErrorWithMsg(c, errcode.ErrInvalidParam, "invalid uid")
		return
	}

	var req FollowRequest
	req.TargetID = targetUserID
	if err := c.ShouldBindJSON(&req); err != nil {
		response.ErrorWithMsg(c, errcode.ErrInvalidParam, err.Error())
		return
	}

	resp, err := h.service.Follow(c, &req)
	if err != nil {
		if e, ok := err.(*errcode.Error); ok {
			response.Error(c, e)
		} else {
			response.Error(c, errcode.ErrInternal)
		}
		return
	}

	response.Success(c, resp)
}

// GetFollowStatus 查询关注状态。
//
//	GET /api/user/:uid/follow/status
//	Header: Authorization: Bearer <access_token>
func (h *SocialHandler) GetFollowStatus(c *gin.Context) {
	targetUID := c.Param("uid")
	targetUserID, err := strconv.ParseInt(targetUID, 10, 64)
	if err != nil {
		response.ErrorWithMsg(c, errcode.ErrInvalidParam, "invalid uid")
		return
	}

	resp, err := h.service.GetFollowStatus(c, targetUserID)
	if err != nil {
		if e, ok := err.(*errcode.Error); ok {
			response.Error(c, e)
		} else {
			response.Error(c, errcode.ErrInternal)
		}
		return
	}

	response.Success(c, resp)
}

// GetFollowingList 关注列表。
//
//	GET /api/user/:uid/following?cursor=0&limit=20
func (h *SocialHandler) GetFollowingList(c *gin.Context) {
	targetUID := c.Param("uid")
	targetUserID, err := strconv.ParseInt(targetUID, 10, 64)
	if err != nil {
		response.ErrorWithMsg(c, errcode.ErrInvalidParam, "invalid uid")
		return
	}

	cursor, _ := strconv.ParseInt(c.DefaultQuery("cursor", "0"), 10, 64)
	limit, _ := strconv.Atoi(c.DefaultQuery("limit", "20"))
	if limit <= 0 || limit > 50 {
		limit = 20
	}

	users, nextCursor, hasMore, err := h.service.GetFollowingList(c, targetUserID, cursor, limit)
	if err != nil {
		if e, ok := err.(*errcode.Error); ok {
			response.Error(c, e)
		} else {
			response.Error(c, errcode.ErrInternal)
		}
		return
	}

	response.CursorPaginated(c, users, nextCursor, hasMore)
}

// GetFollowerList 粉丝列表。
//
//	GET /api/user/:uid/followers?cursor=0&limit=20
func (h *SocialHandler) GetFollowerList(c *gin.Context) {
	targetUID := c.Param("uid")
	targetUserID, err := strconv.ParseInt(targetUID, 10, 64)
	if err != nil {
		response.ErrorWithMsg(c, errcode.ErrInvalidParam, "invalid uid")
		return
	}

	cursor, _ := strconv.ParseInt(c.DefaultQuery("cursor", "0"), 10, 64)
	limit, _ := strconv.Atoi(c.DefaultQuery("limit", "20"))
	if limit <= 0 || limit > 50 {
		limit = 20
	}

	users, nextCursor, hasMore, err := h.service.GetFollowerList(c, targetUserID, cursor, limit)
	if err != nil {
		if e, ok := err.(*errcode.Error); ok {
			response.Error(c, e)
		} else {
			response.Error(c, errcode.ErrInternal)
		}
		return
	}

	response.CursorPaginated(c, users, nextCursor, hasMore)
}

// Block 拉黑/解除拉黑。
//
//	POST /api/user/:uid/block
//	Header: Authorization: Bearer <access_token>
//	Body: { "action": 1 }  // 1拉黑 2解除
func (h *SocialHandler) Block(c *gin.Context) {
	targetUID := c.Param("uid")
	targetUserID, err := strconv.ParseInt(targetUID, 10, 64)
	if err != nil {
		response.ErrorWithMsg(c, errcode.ErrInvalidParam, "invalid uid")
		return
	}

	var req BlacklistRequest
	req.TargetID = targetUserID
	if err := c.ShouldBindJSON(&req); err != nil {
		response.ErrorWithMsg(c, errcode.ErrInvalidParam, err.Error())
		return
	}

	resp, err := h.service.Block(c, &req)
	if err != nil {
		if e, ok := err.(*errcode.Error); ok {
			response.Error(c, e)
		} else {
			response.Error(c, errcode.ErrInternal)
		}
		return
	}

	response.Success(c, resp)
}
```

- [ ] **Step 2: 编译验证**

Run: `go build ./internal/social/...`
Expected: 无报错

---

### Task 11: MQ 消费者

**Files:**
- Create: `internal/mq/consumer/follow_consumer.go`

- [ ] **Step 1: 创建 FollowConsumer**

```go
package consumer

import (
	"context"
	"encoding/json"
	"log"

	"redbook/internal/social"

	"github.com/apache/rocketmq-client-go/v2"
	"github.com/apache/rocketmq-client-go/v2/consumer"
	"github.com/apache/rocketmq-client-go/v2/primitive"
	"github.com/apache/rocketmq-client-go/v2/rlog"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// FollowConsumer 关注/取关消费者。
// 监听 redbook-social_follow topic，将关注记录写入/逻辑删除 t_follow 表。
type FollowConsumer struct {
	db       *gorm.DB
	consumer rocketmq.PushConsumer
}

func NewFollowConsumer(db *gorm.DB, nameServer string) (*FollowConsumer, error) {
	fc := &FollowConsumer{db: db}

	rlog.SetLogLevel("warn")

	c, err := rocketmq.NewPushConsumer(
		consumer.WithNameServer([]string{nameServer}),
		consumer.WithGroupName("redbook-follow-consumer"),
		consumer.WithConsumeGoroutineNums(1),
	)
	if err != nil {
		return nil, err
	}

	if err := c.Subscribe("redbook-social_follow", consumer.MessageSelector{}, fc.handle); err != nil {
		return nil, err
	}

	if err := c.Start(); err != nil {
		return nil, err
	}

	fc.consumer = c
	log.Println("[Follow-Consumer] started, listening on redbook-social_follow")
	return fc, nil
}

func (fc *FollowConsumer) handle(ctx context.Context, msgs ...*primitive.MessageExt) (consumer.ConsumeResult, error) {
	for _, msg := range msgs {
		if err := fc.process(ctx, msg); err != nil {
			log.Printf("[Follow-Consumer] process error: err=%v", err)
			return consumer.ConsumeRetryLater, nil
		}
	}
	return consumer.ConsumeSuccess, nil
}

func (fc *FollowConsumer) process(ctx context.Context, msg *primitive.MessageExt) error {
	var payload struct {
		Action   string `json:"action"`    // "follow:add" 或 "follow:remove"
		UserID   int64  `json:"user_id"`   // 关注者
		TargetID int64  `json:"target_id"` // 被关注者
	}
	if err := json.Unmarshal(msg.Body, &payload); err != nil {
		log.Printf("[Follow-Consumer] unmarshal error: %v", err)
		return nil
	}

	switch payload.Action {
	case "follow:add":
		follow := &social.Follow{
			ID:         snowflake.GenID(),
			UserID:     payload.UserID,
			FollowedID: payload.TargetID,
		}
		return fc.db.WithContext(ctx).
			Clauses(clause.OnConflict{DoNothing: true}).
			Create(follow).Error

	case "follow:remove":
		return fc.db.WithContext(ctx).
			Model(&social.Follow{}).
			Where("user_id = ? AND followed_id = ? AND is_deleted = 0", payload.UserID, payload.TargetID).
			Update("is_deleted", 1).Error

	default:
		log.Printf("[Follow-Consumer] unknown action: %s", payload.Action)
		return nil
	}
}

func (fc *FollowConsumer) Shutdown() error {
	if fc.consumer != nil {
		return fc.consumer.Shutdown()
	}
	return nil
}
```

需要在文件顶部 import 中添加 `"redbook/internal/pkg/snowflake"`。

- [ ] **Step 2: 编译验证**

Run: `go build ./internal/mq/consumer/...`
Expected: 无报错

---

### Task 12: 注册路由

**Files:**
- Modify: `internal/http/router.go`

- [ ] **Step 1: 在 router.go 中注册社交模块路由**

在 import 中添加：
```go
"redbook/internal/social"
```

在 interaction 模块之后添加：
```go
// —— social 模块 ————————————————————————————————
socialRepo := social.NewSocialRepository(db)
socialService := social.NewSocialService(db, socialRepo, prod)
socialHandler := social.NewSocialHandler(socialService)

socialAuth := r.Group("/api/user", middleware.Auth())
{
	socialAuth.POST("/:uid/follow", socialHandler.Follow)            // 关注/取关
	socialAuth.GET("/:uid/follow/status", socialHandler.GetFollowStatus) // 关注状态
	socialAuth.GET("/:uid/following", socialHandler.GetFollowingList)    // 关注列表
	socialAuth.GET("/:uid/followers", socialHandler.GetFollowerList)    // 粉丝列表
	socialAuth.POST("/:uid/block", socialHandler.Block)               // 拉黑/解除
}
```

- [ ] **Step 2: 编译验证**

Run: `go build ./...`
Expected: 无报错

---

### Task 13: 启动 FollowConsumer

**Files:**
- Modify: `cmd/server/main.go`

- [ ] **Step 1: 在 main.go 中启动 FollowConsumer**

在 LikeConsumer 之后添加：
```go
// 7.2 启动关注 Consumer（监听 redbook-social_follow topic，异步写 t_follow 表）
followConsumer, err := consumer.NewFollowConsumer(db, cfg.RocketMQ.NameServer)
if err != nil {
	log.Fatalf("init follow consumer failed: %v", err)
}
defer followConsumer.Shutdown()
```

- [ ] **Step 2: 编译验证**

Run: `go build ./...`
Expected: 无报错

- [ ] **Step 3: 创建 RocketMQ topic**

```bash
docker exec rmqnamesrv /home/rocketmq/rocketmq-5.3.1/bin/mqadmin updateTopic -n localhost:9876 -c DefaultCluster -t redbook-social_follow
```

Expected: `create topic to rmqbroker:10911 success.`

- [ ] **Step 4: 提交**

```bash
git add scripts/lua/ internal/social/ internal/pkg/cache/ internal/mq/consumer/follow_consumer.go internal/http/router.go cmd/server/main.go
git commit -m "feat(social): implement full follow module with Redis + MQ"
```

---

### Task 14: 手动测试

- [ ] **Step 1: 启动服务**

Run: `go run cmd/server/main.go`
Expected: 服务启动，FollowConsumer 打印 `started, listening on redbook-social_follow`

- [ ] **Step 2: 测试关注**

```bash
# 登录获取 token（用户 A）
curl -X POST http://localhost:8080/api/user/login \
  -H "Content-Type: application/json" \
  -d '{"phone":"13800000001","password":"123456"}'

# 用户 A 关注用户 B
curl -X POST http://localhost:8080/api/user/{userB_uid}/follow \
  -H "Authorization: Bearer {token}" \
  -H "Content-Type: application/json" \
  -d '{"action":1}'
```

Expected: 返回 `{"code":0,"message":"ok","data":{"target_id":...,"action":1,"following_count":1,"follower_count":1}}`

- [ ] **Step 3: 测试关注状态**

```bash
curl -X GET http://localhost:8080/api/user/{userB_uid}/follow/status \
  -H "Authorization: Bearer {token}"
```

Expected: 返回 `{"code":0,"message":"ok","data":{"target_user_id":...,"is_following":true,"is_followed_by":false,"is_mutual":false}}`

- [ ] **Step 4: 测试取关**

```bash
curl -X POST http://localhost:8080/api/user/{userB_uid}/follow \
  -H "Authorization: Bearer {token}" \
  -H "Content-Type: application/json" \
  -d '{"action":2}'
```

Expected: 返回 `{"code":0,"message":"ok","data":{"target_id":...,"action":2,"following_count":0,"follower_count":0}}`

- [ ] **Step 5: 测试拉黑**

```bash
curl -X POST http://localhost:8080/api/user/{userB_uid}/block \
  -H "Authorization: Bearer {token}" \
  -H "Content-Type: application/json" \
  -d '{"action":1}'
```

Expected: 返回 `{"code":0,"message":"ok","data":{"target_id":...,"action":1}}`

- [ ] **Step 6: 测试关注列表**

```bash
curl -X GET "http://localhost:8080/api/user/{userA_uid}/following?cursor=0&limit=20" \
  -H "Authorization: Bearer {token}"
```

Expected: 返回关注列表（游标分页格式）
