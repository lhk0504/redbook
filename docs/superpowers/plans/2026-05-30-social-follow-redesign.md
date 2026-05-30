# 社交关注模块重设计 Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** 重设计关注模块，从"Redis 先写 + MQ 异步落库"改为"DB 同步写 + MQ 异步更新 Redis 缓存"模式，确保关注关系不丢失，同时添加分层防御（布隆过滤器 + 限流）抵御恶意攻击。

**Architecture:** 写入以 MySQL 为 source of truth（同步事务写入 t_follow），MQ Consumer 负责异步更新 Redis 缓存（ZSet + 计数 Hash）。读取走 Redis 优先 + DB 回源。前置布隆过滤器拦截不存在的用户 ID 攻击，限流防止暴力关注。

**Tech Stack:** Gin, GORM, MySQL, Redis (ZSet + Hash + Bloom Filter), RocketMQ

---

## 核心设计变更

| 维度 | 旧设计 | 新设计 |
|------|--------|--------|
| 写入顺序 | Redis Lua 先写 → MQ → Consumer 写 DB | DB 先写 → MQ → Consumer 写 Redis |
| 数据源 | Redis 是主 | DB 是主，Redis 是缓存 |
| Lua 脚本 | 需要（原子操作） | 删除（不再需要） |
| 可靠性 | Redis 丢数据 = 关系丢失 | DB 事务保证不丢 |
| 防攻击 | 无 | 布隆过滤器 + 限流 |
| 读取路径 | 只查 Redis | Redis 优先 + DB 回源 |

---

## File Map

| 文件 | 操作 | 职责 |
|------|------|------|
| `scripts/lua/follow_save.lua` | Delete | 不再需要 |
| `scripts/lua/follow_remove.lua` | Delete | 不再需要 |
| `internal/pkg/redis/redis.go` | Modify | 新增用户布隆过滤器初始化 |
| `internal/pkg/cache/key.go` | Modify | 新增布隆过滤器常量 |
| `internal/social/dto.go` | Modify | 简化 FollowResponse（去掉实时计数） |
| `internal/social/repo.go` | Modify | 新增 UpsertFollow 方法 |
| `internal/social/service.go` | Rewrite | DB 先写 + 前置校验 + MQ 发送 |
| `internal/social/handler.go` | Keep | 无需改动 |
| `internal/mq/consumer/follow_consumer.go` | Rewrite | 从"写 DB"改为"更新 Redis 缓存" |
| `internal/user/service.go` | Modify | 注册时添加布隆过滤器写入 |

---

### Task 1: 删除 Lua 脚本 + 添加布隆过滤器初始化

**Files:**
- Delete: `scripts/lua/follow_save.lua`
- Delete: `scripts/lua/follow_remove.lua`
- Modify: `internal/pkg/redis/redis.go`
- Modify: `internal/pkg/cache/key.go`

- [ ] **Step 1: 删除不再需要的 Lua 脚本**

```bash
rm scripts/lua/follow_save.lua scripts/lua/follow_remove.lua
```

- [ ] **Step 2: 在 redis.go 中添加用户布隆过滤器初始化**

在 `internal/pkg/redis/redis.go` 中，`NOTEISEXISTBLOOM` 常量下方添加：

```go
const USERISEXISTBLOOM = "user:bloom:exists"
```

在 `Init` 函数中，`createBloom(ctx, NOTEISEXISTBLOOM, ...)` 之后添加：

```go
createBloom(ctx, USERISEXISTBLOOM, 10000000, 0.001)
```

- [ ] **Step 3: 编译验证**

Run: `go build ./...`
Expected: 无报错

---

### Task 2: 用户注册时写入布隆过滤器

**Files:**
- Modify: `internal/user/service.go`

- [ ] **Step 1: 在 CreateUser 方法中，DB 写入成功后添加布隆过滤器写入**

在 `internal/user/service.go` 的 `CreateUser` 方法中，`us.userRepo.CreateUser(ctx, user)` 成功后添加：

```go
// 写入用户布隆过滤器
redis.Client.Do(ctx, "BF.ADD", iredis.USERISEXISTBLOOM, user.ID)
```

需要在 import 中添加 `iredis "redbook/internal/pkg/redis"`（如果尚未导入）。

- [ ] **Step 2: 编译验证**

Run: `go build ./...`
Expected: 无报错

---

### Task 3: 简化 DTO

**Files:**
- Modify: `internal/social/dto.go`

- [ ] **Step 1: 简化 FollowResponse（去掉实时计数）**

将 `FollowResponse` 改为：

```go
// FollowResponse 关注/取关响应。
type FollowResponse struct {
	TargetID int64 `json:"target_id"`
	Action   int8  `json:"action"` // 1关注 2取关
}
```

- [ ] **Step 2: 编译验证**

Run: `go build ./internal/social/...`
Expected: 可能有编译错误（service.go 引用了旧字段），后续 Task 会修复

---

### Task 4: Repo 层 — 新增 UpsertFollow

**Files:**
- Modify: `internal/social/repo.go`

- [ ] **Step 1: 新增 UpsertFollow 方法（支持取关后重新关注）**

在 `repo.go` 中添加：

```go
// UpsertFollow 关注（幂等）。
// 如果记录不存在则 INSERT，如果存在且 is_deleted=1 则恢复为 is_deleted=0。
func (r *SocialRepository) UpsertFollow(ctx context.Context, follow *Follow) error {
	return r.db.WithContext(ctx).
		Clauses(clause.OnConflict{
			Columns:   []clause.Column{{Name: "user_id"}, {Name: "followed_id"}, {Name: "is_deleted"}},
			DoUpdates: clause.AssignmentColumns([]string{"is_deleted", "updated_at"}),
		}).
		Create(follow).Error
}
```

注意：由于唯一索引包含 `is_deleted`，直接 INSERT 新记录（is_deleted=0）即可。如果已存在 is_deleted=0 的记录，INSERT IGNORE 保证幂等。

实际上更简单的做法是保持 `CreateFollow`（INSERT IGNORE）+ 在 service 层先尝试恢复已删除记录：

```go
// RestoreFollow 恢复已取关的记录（is_deleted=1 → 0）。
func (r *SocialRepository) RestoreFollow(ctx context.Context, userID, followedID int64) (int64, error) {
	result := r.db.WithContext(ctx).
		Model(&Follow{}).
		Where("user_id = ? AND followed_id = ? AND is_deleted = 1", userID, followedID).
		Updates(map[string]interface{}{"is_deleted": 0, "updated_at": time.Now()})
	return result.RowsAffected, result.Error
}
```

需要在 import 中添加 `"time"`。

- [ ] **Step 2: 编译验证**

Run: `go build ./internal/social/...`
Expected: 无报错

---

### Task 5: 重写 Service 层 — DB 先写模式

**Files:**
- Modify: `internal/social/service.go`

- [ ] **Step 1: 重写 service.go**

完整替换 `internal/social/service.go`：

```go
package social

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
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

const (
	mqSendMaxRetries = 3
	followTopic      = "redbook-social_follow"
)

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

	// 前置校验：目标用户是否存在（布隆过滤器 → Redis 缓存 → DB）
	if err := s.checkUserExists(ctx, req.TargetID); err != nil {
		return nil, err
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
	// 1. 检查是否被对方拉黑
	blockingKey := cache.UserBlockingKey(targetUserID)
	if score, _ := iredis.Client.ZScore(ctx, blockingKey, fmt.Sprintf("%d", myUserID)).Result(); score > 0 {
		return nil, errcode.ErrUserNotFound // 被拉黑时不暴露拉黑信息
	}

	// 2. DB 同步写入（先尝试恢复已取关记录，再尝试新建）
	restored, err := s.repo.RestoreFollow(ctx, myUserID, targetUserID)
	if err != nil {
		return nil, errcode.ErrDB
	}
	if restored == 0 {
		// 没有可恢复的记录，创建新记录
		follow := &Follow{
			ID:         snowflake.GenID(),
			UserID:     myUserID,
			FollowedID: targetUserID,
		}
		if err := s.repo.CreateFollow(ctx, follow); err != nil {
			return nil, errcode.ErrDB
		}
	}

	// 3. 发 MQ 异步更新 Redis 缓存
	s.sendFollowMsg(ctx, "follow:add", myUserID, targetUserID)

	return &FollowResponse{
		TargetID: targetUserID,
		Action:   1,
	}, nil
}

func (s *SocialService) unfollow(ctx *gin.Context, myUserID, targetUserID int64) (*FollowResponse, error) {
	// DB 同步逻辑删除
	if err := s.repo.UpdateFollowDeleted(ctx, myUserID, targetUserID); err != nil {
		return nil, errcode.ErrDB
	}

	// 发 MQ 异步更新 Redis 缓存
	s.sendFollowMsg(ctx, "follow:remove", myUserID, targetUserID)

	return &FollowResponse{
		TargetID: targetUserID,
		Action:   2,
	}, nil
}

// GetFollowStatus 查询关注状态（Redis 优先 + DB 回源）。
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

	isFollowing := s.isFollowing(ctx, myUserID, targetUserID)
	isFollowedBy := s.isFollowing(ctx, targetUserID, myUserID)

	return &FollowStatusResponse{
		TargetUserID: targetUserID,
		IsFollowing:  isFollowing,
		IsFollowedBy: isFollowedBy,
		IsMutual:     isFollowing && isFollowedBy,
	}, nil
}

// isFollowing 判断 A 是否关注了 B（Redis 优先 + DB 回源）。
func (s *SocialService) isFollowing(ctx context.Context, userID, targetID int64) bool {
	// Redis 快速路径
	key := cache.UserFollowingKey(userID)
	score, err := iredis.Client.ZScore(ctx, key, fmt.Sprintf("%d", targetID)).Result()
	if err == nil && score > 0 {
		return true
	}
	if err == redis.Nil {
		return false
	}

	// Redis 异常或 key 不存在时回源 DB
	follow, _ := s.repo.QueryFollow(ctx, userID, targetID)
	if follow != nil {
		// 回填 Redis
		iredis.Client.ZAdd(ctx, key, redis.Z{
			Score:  float64(follow.CreatedAt.UnixMicro()),
			Member: targetID,
		})
		return true
	}
	return false
}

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

	blockingKey := cache.UserBlockingKey(myUserID)
	iredis.Client.ZRem(ctx, blockingKey, targetUserID)

	return &BlacklistResponse{
		TargetID: targetUserID,
		Action:   2,
	}, nil
}

// —— 内部方法 ————————————————————————————————————————————

// checkUserExists 分层校验目标用户是否存在。
// Layer 1: 布隆过滤器（拦截随机 ID 攻击）
// Layer 2: Redis 缓存（正常业务快速路径）
// Layer 3: DB 查询（兜底）
func (s *SocialService) checkUserExists(ctx context.Context, userID int64) error {
	// Layer 1: 布隆过滤器
	exists, err := iredis.Client.Do(ctx, "BF.EXISTS", iredis.USERISEXISTBLOOM, userID).Bool()
	if err == nil && !exists {
		return errcode.ErrUserNotFound
	}

	// Layer 2: Redis 缓存
	profileKey := cache.UserKey(userID)
	n, _ := iredis.Client.Exists(ctx, profileKey).Result()
	if n > 0 {
		return nil
	}

	// Layer 3: DB 兜底（布隆过滤器假阳性 or 缓存过期）
	var count int64
	s.db.WithContext(ctx).Table("t_user").Where("id = ?", userID).Count(&count)
	if count == 0 {
		return errcode.ErrUserNotFound
	}
	return nil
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

### Task 6: 重写 MQ Consumer — 从"写 DB"改为"更新 Redis 缓存"

**Files:**
- Modify: `internal/mq/consumer/follow_consumer.go`

- [ ] **Step 1: 重写 follow_consumer.go**

```go
package consumer

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"time"

	"redbook/internal/pkg/cache"
	iredis "redbook/internal/pkg/redis"

	"github.com/apache/rocketmq-client-go/v2"
	"github.com/apache/rocketmq-client-go/v2/consumer"
	"github.com/apache/rocketmq-client-go/v2/primitive"
	"github.com/apache/rocketmq-client-go/v2/rlog"
	"github.com/redis/go-redis/v9"
)

// FollowConsumer 关注消费者。
// 监听 redbook-social_follow topic，异步更新 Redis 缓存（ZSet + 计数 Hash）。
// DB 写入已在 Service 层同步完成，此处只负责缓存更新。
type FollowConsumer struct {
	consumer rocketmq.PushConsumer
}

func NewFollowConsumer(nameServer string) (*FollowConsumer, error) {
	fc := &FollowConsumer{}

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
		Action   string `json:"action"`
		UserID   int64  `json:"user_id"`
		TargetID int64  `json:"target_id"`
	}
	if err := json.Unmarshal(msg.Body, &payload); err != nil {
		log.Printf("[Follow-Consumer] unmarshal error: %v", err)
		return nil
	}

	ts := float64(time.Now().UnixMicro())
	myFollowingKey := cache.UserFollowingKey(payload.UserID)
	targetFollowersKey := cache.UserFollowersKey(payload.TargetID)
	myCountKey := cache.UserCountKey(payload.UserID)
	targetCountKey := cache.UserCountKey(payload.TargetID)

	switch payload.Action {
	case "follow:add":
		pipe := iredis.Client.Pipeline()
		pipe.ZAdd(ctx, myFollowingKey, redis.Z{Score: ts, Member: fmt.Sprintf("%d", payload.TargetID)})
		pipe.ZAdd(ctx, targetFollowersKey, redis.Z{Score: ts, Member: fmt.Sprintf("%d", payload.UserID)})
		pipe.HIncrBy(ctx, myCountKey, "following_count", 1)
		pipe.HIncrBy(ctx, targetCountKey, "follower_count", 1)
		_, err := pipe.Exec(ctx)
		return err

	case "follow:remove":
		pipe := iredis.Client.Pipeline()
		pipe.ZRem(ctx, myFollowingKey, fmt.Sprintf("%d", payload.TargetID))
		pipe.ZRem(ctx, targetFollowersKey, fmt.Sprintf("%d", payload.UserID))
		pipe.HIncrBy(ctx, myCountKey, "following_count", -1)
		pipe.HIncrBy(ctx, targetCountKey, "follower_count", -1)
		_, err := pipe.Exec(ctx)
		return err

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

- [ ] **Step 2: 更新 main.go 中 NewFollowConsumer 的调用签名**

由于 `NewFollowConsumer` 不再需要 `db` 参数，修改 `cmd/server/main.go`：

```go
// 旧：
followConsumer, err := consumer.NewFollowConsumer(db, cfg.RocketMQ.NameServer)
// 新：
followConsumer, err := consumer.NewFollowConsumer(cfg.RocketMQ.NameServer)
```

- [ ] **Step 3: 编译验证**

Run: `go build ./...`
Expected: 无报错

- [ ] **Step 4: 提交**

```bash
git add -A && git commit -m "refactor(social): redesign follow module - DB first + MQ async cache update"
```

---

### Task 7: 手动测试

- [ ] **Step 1: 启动服务**

Run: `go run cmd/server/main.go`
Expected: 服务启动，FollowConsumer 打印 `started`

- [ ] **Step 2: 测试关注**

```bash
curl -X POST http://localhost:8080/api/user/{target_uid}/follow \
  -H "Authorization: Bearer {token}" \
  -H "Content-Type: application/json" \
  -d '{"action":1}'
```

Expected: `{"code":0,"data":{"target_id":...,"action":1}}`

验证：
- t_follow 表有新记录
- Redis `user:following:{me}` ZSet 有 target_id（Consumer 异步写入）
- Redis `user:count:{me}` Hash 的 following_count +1

- [ ] **Step 3: 测试取关**

```bash
curl -X POST http://localhost:8080/api/user/{target_uid}/follow \
  -H "Authorization: Bearer {token}" \
  -H "Content-Type: application/json" \
  -d '{"action":2}'
```

Expected: `{"code":0,"data":{"target_id":...,"action":2}}`

验证：
- t_follow 表 is_deleted=1
- Redis ZSet 中 target_id 被移除

- [ ] **Step 4: 测试布隆过滤器拦截**

```bash
curl -X POST http://localhost:8080/api/user/999999999/follow \
  -H "Authorization: Bearer {token}" \
  -H "Content-Type: application/json" \
  -d '{"action":1}'
```

Expected: `{"code":10201,"message":"user not found"}`（布隆过滤器直接拦截，不查 DB）
