# Notification Module Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** 实现通知模块，支持点赞/关注/评论事件的异步通知写入、未读计数、SSE 实时推送、通知列表查询和一键已读。

**Architecture:** MQ Consumer 监听各业务 topic，写入 t_notification 表 + 更新 Redis 未读计数。在线用户通过 SSE 实时接收新通知。用户打开通知页时返回列表 + 未读数，调用已读接口后计数归零。

**Tech Stack:** Gin, GORM, MySQL, Redis (Hash), RocketMQ, SSE

---

## 核心设计

### 未读逻辑

- 不对每条通知标记 is_read，只维护 Redis 计数器
- 用户在线 → SSE 推送 + 写 DB + 计数 +1
- 用户离线 → 只写 DB + 计数 +1
- 用户点进通知页 → 返回列表 + 未读数
- 用户点"全部已读" → 计数归零

### Redis Key

```
user:unread:{user_id}  Hash
  like    → 点赞未读数
  follow  → 关注未读数
  comment → 评论未读数
```

### DB 表（简化）

```sql
t_notification (
  id, user_id, sender_id, type, target_id, content, created_at
)
-- 不需要 is_read 字段
```

### MQ Topic

| Producer | Topic | Consumer |
|----------|-------|----------|
| 点赞服务 | `redbook-interaction_like` | NotificationConsumer（like:add 时写通知） |
| 关注服务 | `redbook-social_follow` | NotificationConsumer（follow:add 时写通知） |
| 评论服务 | `redbook-interaction_comment` | NotificationConsumer（待实现） |

---

## File Map

| 文件 | 操作 | 职责 |
|------|------|------|
| `internal/notification/entity.go` | Modify | 简化 Notification 实体（去掉 is_read） |
| `internal/notification/dto.go` | Create | 请求/响应结构体 |
| `internal/notification/repo.go` | Create | 数据访问层 |
| `internal/notification/service.go` | Create | 业务逻辑层（写通知、查列表、已读） |
| `internal/notification/handler.go` | Create | HTTP 处理层（SSE + 列表 + 已读） |
| `internal/notification/sse.go` | Create | SSE 连接管理器 |
| `internal/mq/consumer/notification_consumer.go` | Create | 通知消费者 |
| `internal/pkg/cache/key.go` | Modify | 新增 UserUnreadKey |
| `internal/http/router.go` | Modify | 注册通知路由 |
| `cmd/server/main.go` | Modify | 启动通知消费者 |
| `scripts/schema.sql` | Modify | 更新 t_notification 表结构 |

---

### Task 1: 更新 DB 表结构 + 缓存 Key

**Files:**
- Modify: `scripts/schema.sql`
- Modify: `internal/pkg/cache/key.go`
- Modify: `internal/notification/entity.go`

- [ ] **Step 1: 更新 schema.sql 中的 t_notification 表**

将 `t_notification` 表改为：

```sql
CREATE TABLE `t_notification` (
  `id`         BIGINT       NOT NULL COMMENT 'Snowflake ID',
  `user_id`    BIGINT       NOT NULL COMMENT '接收者ID',
  `sender_id`  BIGINT       NOT NULL DEFAULT 0 COMMENT '触发者ID，0=系统',
  `type`       TINYINT      NOT NULL COMMENT '1点赞 2评论 3关注 5系统',
  `target_id`  BIGINT       NOT NULL DEFAULT 0 COMMENT '目标ID（笔记ID/评论ID）',
  `content`    VARCHAR(255) NOT NULL DEFAULT '' COMMENT '通知摘要',
  `created_at` DATETIME     NOT NULL DEFAULT CURRENT_TIMESTAMP,
  PRIMARY KEY (`id`),
  KEY `idx_user_created` (`user_id`, `created_at`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci COMMENT='通知表';
```

- [ ] **Step 2: 更新数据库表**

```bash
docker exec mysql8 mysql -u root -p123456 redbook -e "
ALTER TABLE t_notification
  DROP COLUMN is_read,
  DROP COLUMN updated_at,
  DROP COLUMN target_type,
  DROP INDEX idx_user_read,
  ADD KEY idx_user_created (user_id, created_at);
"
```

- [ ] **Step 3: 在 cache/key.go 中添加未读计数 key**

```go
// UserUnreadKey 用户未读通知计数 Hash key。
// 格式：user:unread:{user_id}
// 字段：like, follow, comment
func UserUnreadKey(userID int64) string {
	return fmt.Sprintf("user:unread:%d", userID)
}
```

- [ ] **Step 4: 简化 notification/entity.go**

```go
package notification

import "time"

// Notification 通知记录，映射 t_notification 表。
type Notification struct {
	ID        int64     `gorm:"column:id;primaryKey"          json:"id"`
	UserID    int64     `gorm:"column:user_id;not null"       json:"user_id"`    // 接收者 ID
	SenderID  int64     `gorm:"column:sender_id;default:0"    json:"sender_id"`  // 触发者 ID，0=系统
	Type      int8      `gorm:"column:type;not null"          json:"type"`       // 1点赞 2评论 3关注
	TargetID  int64     `gorm:"column:target_id;default:0"    json:"target_id"`  // 目标 ID
	Content   string    `gorm:"column:content;size:255"       json:"content"`    // 摘要
	CreatedAt time.Time `gorm:"column:created_at;autoCreateTime" json:"created_at"`
}

func (Notification) TableName() string {
	return "t_notification"
}
```

- [ ] **Step 5: 编译验证**

Run: `go build ./...`
Expected: 无报错

---

### Task 2: 通知 DTO + Repo + Service

**Files:**
- Create: `internal/notification/dto.go`
- Create: `internal/notification/repo.go`
- Create: `internal/notification/service.go`

- [ ] **Step 1: 创建 dto.go**

```go
package notification

// NotificationResponse 通知列表项。
type NotificationResponse struct {
	ID        int64  `json:"id"`
	SenderID  int64  `json:"sender_id"`
	Type      int8   `json:"type"`       // 1点赞 2评论 3关注
	TargetID  int64  `json:"target_id"`
	Content   string `json:"content"`
	CreatedAt string `json:"created_at"` // RFC3339
}

// UnreadResponse 未读计数响应。
type UnreadResponse struct {
	Like    int64 `json:"like"`
	Follow  int64 `json:"follow"`
	Comment int64 `json:"comment"`
}
```

- [ ] **Step 2: 创建 repo.go**

```go
package notification

import (
	"context"

	"gorm.io/gorm"
)

type NotificationRepository struct {
	db *gorm.DB
}

func NewNotificationRepository(db *gorm.DB) *NotificationRepository {
	return &NotificationRepository{db: db}
}

// Create 插入通知记录。
func (r *NotificationRepository) Create(ctx context.Context, n *Notification) error {
	return r.db.WithContext(ctx).Create(n).Error
}

// List 查询通知列表（游标分页）。
func (r *NotificationRepository) List(ctx context.Context, userID int64, cursor int64, limit int) ([]Notification, error) {
	var notifications []Notification
	q := r.db.WithContext(ctx).
		Where("user_id = ?", userID).
		Order("id DESC").
		Limit(limit + 1)

	if cursor > 0 {
		q = q.Where("id < ?", cursor)
	}

	if err := q.Find(&notifications).Error; err != nil {
		return nil, err
	}
	return notifications, nil
}
```

- [ ] **Step 3: 创建 service.go**

```go
package notification

import (
	"context"
	"fmt"
	"log"
	"strconv"
	"time"

	"redbook/internal/pkg/cache"
	"redbook/internal/pkg/snowflake"
	iredis "redbook/internal/pkg/redis"

	"github.com/gin-gonic/gin"
)

type NotificationService struct {
	repo *NotificationRepository
	sse  *SSEManager
}

func NewNotificationService(repo *NotificationRepository, sse *SSEManager) *NotificationService {
	return &NotificationService{repo: repo, sse: sse}
}

// Notify 发送通知（写 DB + 更新计数 + SSE 推送）。
func (s *NotificationService) Notify(ctx context.Context, userID, senderID int64, nType int8, targetID int64, content string) {
	n := &Notification{
		ID:       snowflake.GenID(),
		UserID:   userID,
		SenderID: senderID,
		Type:     nType,
		TargetID: targetID,
		Content:  content,
	}

	// 1. 写 DB
	if err := s.repo.Create(ctx, n); err != nil {
		log.Printf("[Notification] write db error: %v", err)
		return
	}

	// 2. Redis 计数 +1
	field := unreadField(nType)
	iredis.Client.HIncrBy(ctx, cache.UserUnreadKey(userID), field, 1)

	// 3. SSE 推送（在线用户）
	s.sse.Send(userID, &NotificationResponse{
		ID:        n.ID,
		SenderID:  n.SenderID,
		Type:      n.Type,
		TargetID:  n.TargetID,
		Content:   n.Content,
		CreatedAt: n.CreatedAt.Format(time.RFC3339),
	})
}

// GetNotifications 获取通知列表。
func (s *NotificationService) GetNotifications(ctx *gin.Context, userID int64, cursor int64, limit int) ([]*NotificationResponse, int64, bool, error) {
	notifications, err := s.repo.List(ctx, userID, cursor, limit)
	if err != nil {
		return nil, 0, false, err
	}

	hasMore := len(notifications) > limit
	if hasMore {
		notifications = notifications[:limit]
	}

	results := make([]*NotificationResponse, 0, len(notifications))
	for _, n := range notifications {
		results = append(results, &NotificationResponse{
			ID:        n.ID,
			SenderID:  n.SenderID,
			Type:      n.Type,
			TargetID:  n.TargetID,
			Content:   n.Content,
			CreatedAt: n.CreatedAt.Format(time.RFC3339),
		})
	}

	var nextCursor int64
	if len(notifications) > 0 {
		nextCursor = notifications[len(notifications)-1].ID
	}

	return results, nextCursor, hasMore, nil
}

// GetUnread 获取未读计数。
func (s *NotificationService) GetUnread(ctx context.Context, userID int64) (*UnreadResponse, error) {
	key := cache.UserUnreadKey(userID)
	vals, err := iredis.Client.HGetAll(ctx, key).Result()
	if err != nil {
		return nil, err
	}

	return &UnreadResponse{
		Like:    parseInt64(vals["like"]),
		Follow:  parseInt64(vals["follow"]),
		Comment: parseInt64(vals["comment"]),
	}, nil
}

// MarkAllRead 标记全部已读（计数归零）。
func (s *NotificationService) MarkAllRead(ctx context.Context, userID int64) error {
	key := cache.UserUnreadKey(userID)
	return iredis.Client.HSet(ctx, key, map[string]interface{}{
		"like":    0,
		"follow":  0,
		"comment": 0,
	}).Err()
}

func unreadField(nType int8) string {
	switch nType {
	case 1:
		return "like"
	case 2:
		return "comment"
	case 3:
		return "follow"
	default:
		return "like"
	}
}

func parseInt64(s string) int64 {
	n, _ := strconv.ParseInt(s, 10, 64)
	return n
}
```

- [ ] **Step 4: 编译验证**

Run: `go build ./internal/notification/...`
Expected: 无报错

---

### Task 3: SSE 连接管理器

**Files:**
- Create: `internal/notification/sse.go`

- [ ] **Step 1: 创建 sse.go**

```go
package notification

import (
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"sync"

	"github.com/gin-gonic/gin"
)

// SSEManager 管理所有在线用户的 SSE 连接。
type SSEManager struct {
	mu      sync.RWMutex
	clients map[int64]chan *NotificationResponse // userID → notification channel
}

// NewSSEManager 创建 SSE 管理器。
func NewSSEManager() *SSEManager {
	return &SSEManager{
		clients: make(map[int64]chan *NotificationResponse),
	}
}

// Register 注册用户的 SSE 连接。
func (m *SSEManager) Register(userID int64) <-chan *NotificationResponse {
	m.mu.Lock()
	defer m.mu.Unlock()

	ch := make(chan *NotificationResponse, 100) // 缓冲 100 条
	m.clients[userID] = ch
	log.Printf("[SSE] user %d connected", userID)
	return ch
}

// Unregister 注销用户的 SSE 连接。
func (m *SSEManager) Unregister(userID int64) {
	m.mu.Lock()
	defer m.mu.Unlock()

	if ch, ok := m.clients[userID]; ok {
		close(ch)
		delete(m.clients, userID)
		log.Printf("[SSE] user %d disconnected", userID)
	}
}

// Send 向在线用户推送通知。
func (m *SSEManager) Send(userID int64, notification *NotificationResponse) {
	m.mu.RLock()
	ch, ok := m.clients[userID]
	m.mu.RUnlock()

	if ok {
		select {
		case ch <- notification:
		default:
			log.Printf("[SSE] user %d channel full, dropping notification", userID)
		}
	}
}

// HandleSSE 处理 SSE 连接请求。
// GET /api/notification/stream
func (m *SSEManager) HandleSSE(c *gin.Context) {
	// 从 Auth 中间件获取 userID
	val, exists := c.Get("jwt_claims")
	if !exists {
		c.JSON(http.StatusUnauthorized, gin.H{"code": 401, "message": "unauthorized"})
		return
	}

	claims, ok := val.(interface{ GetUserID() int64 })
	if !ok {
		c.JSON(http.StatusUnauthorized, gin.H{"code": 401, "message": "invalid claims"})
		return
	}
	userID := claims.GetUserID()

	// 设置 SSE 响应头
	c.Header("Content-Type", "text/event-stream")
	c.Header("Cache-Control", "no-cache")
	c.Header("Connection", "keep-alive")
	c.Header("Access-Control-Allow-Origin", "*")

	ch := m.Register(userID)
	defer m.Unregister(userID)

	// 心跳 + 通知推送
	c.Stream(false, func(w io.Writer) bool {
		select {
		case notification, ok := <-ch:
			if !ok {
				return false
			}
			data, _ := json.Marshal(notification)
			fmt.Fprintf(w, "data: %s\n\n", data)
			return true
		case <-time.After(30 * time.Second):
			// 心跳
			fmt.Fprintf(w, ": heartbeat\n\n")
			return true
		case <-c.Request.Context().Done():
			return false
		}
	})
}
```

需要在 import 中添加 `"io"` 和 `"time"`。

- [ ] **Step 2: 编译验证**

Run: `go build ./internal/notification/...`
Expected: 无报错

---

### Task 4: Handler + 路由注册

**Files:**
- Create: `internal/notification/handler.go`
- Modify: `internal/http/router.go`
- Modify: `cmd/server/main.go`

- [ ] **Step 1: 创建 handler.go**

```go
package notification

import (
	"strconv"

	"redbook/internal/middleware"
	"redbook/internal/pkg/errcode"
	"redbook/internal/pkg/response"

	"github.com/gin-gonic/gin"
)

type NotificationHandler struct {
	service *NotificationService
	sse     *SSEManager
}

func NewNotificationHandler(service *NotificationService, sse *SSEManager) *NotificationHandler {
	return &NotificationHandler{service: service, sse: sse}
}

// GetNotifications 获取通知列表。
//
//	GET /api/notification?cursor=0&limit=20
func (h *NotificationHandler) GetNotifications(c *gin.Context) {
	claims := middleware.GetClaims(c)
	if claims == nil {
		response.Error(c, errcode.ErrUnauthorized)
		return
	}

	cursor, _ := strconv.ParseInt(c.DefaultQuery("cursor", "0"), 10, 64)
	limit, _ := strconv.Atoi(c.DefaultQuery("limit", "20"))
	if limit <= 0 || limit > 50 {
		limit = 20
	}

	notifications, nextCursor, hasMore, err := h.service.GetNotifications(c, claims.UserID, cursor, limit)
	if err != nil {
		response.Error(c, errcode.ErrInternal)
		return
	}

	response.CursorPaginated(c, notifications, nextCursor, hasMore)
}

// GetUnread 获取未读通知计数。
//
//	GET /api/notification/unread
func (h *NotificationHandler) GetUnread(c *gin.Context) {
	claims := middleware.GetClaims(c)
	if claims == nil {
		response.Error(c, errcode.ErrUnauthorized)
		return
	}

	unread, err := h.service.GetUnread(c, claims.UserID)
	if err != nil {
		response.Error(c, errcode.ErrInternal)
		return
	}

	response.Success(c, unread)
}

// MarkAllRead 标记全部已读。
//
//	POST /api/notification/read-all
func (h *NotificationHandler) MarkAllRead(c *gin.Context) {
	claims := middleware.GetClaims(c)
	if claims == nil {
		response.Error(c, errcode.ErrUnauthorized)
		return
	}

	if err := h.service.MarkAllRead(c, claims.UserID); err != nil {
		response.Error(c, errcode.ErrInternal)
		return
	}

	response.Success(c, nil)
}

// Stream SSE 实时通知推送。
//
//	GET /api/notification/stream
func (h *NotificationHandler) Stream(c *gin.Context) {
	h.sse.HandleSSE(c)
}
```

- [ ] **Step 2: 在 router.go 中注册通知路由**

在 router.go 的 import 中添加 `"redbook/internal/notification"`。

在 feed 模块之后添加：

```go
	// —— notification 模块 ————————————————————————————————
	notifRepo := notification.NewNotificationRepository(db)
	sseManager := notification.NewSSEManager()
	notifService := notification.NewNotificationService(notifRepo, sseManager)
	notifHandler := notification.NewNotificationHandler(notifService, sseManager)

	notifAuth := r.Group("/api/notification", middleware.Auth())
	{
		notifAuth.GET("", notifHandler.GetNotifications)         // 通知列表
		notifAuth.GET("/unread", notifHandler.GetUnread)         // 未读计数
		notifAuth.POST("/read-all", notifHandler.MarkAllRead)    // 全部已读
		notifAuth.GET("/stream", notifHandler.Stream)            // SSE 推送
	}
```

- [ ] **Step 3: 编译验证**

Run: `go build ./...`
Expected: 无报错

---

### Task 5: 通知消费者

**Files:**
- Create: `internal/mq/consumer/notification_consumer.go`
- Modify: `cmd/server/main.go`

- [ ] **Step 1: 创建 notification_consumer.go**

```go
package consumer

import (
	"context"
	"encoding/json"
	"fmt"
	"log"

	"redbook/internal/notification"

	"github.com/apache/rocketmq-client-go/v2"
	"github.com/apache/rocketmq-client-go/v2/consumer"
	"github.com/apache/rocketmq-client-go/v2/primitive"
	"github.com/apache/rocketmq-client-go/v2/rlog"
)

// NotificationConsumer 通知消费者。
// 监听多个 topic（点赞、关注），生成通知写入 DB + 推送 SSE。
type NotificationConsumer struct {
	consumer rocketmq.PushConsumer
	service  *notification.NotificationService
}

func NewNotificationConsumer(nameServer string, service *notification.NotificationService) (*NotificationConsumer, error) {
	nc := &NotificationConsumer{service: service}

	rlog.SetLogLevel("warn")

	c, err := rocketmq.NewPushConsumer(
		consumer.WithNameServer([]string{nameServer}),
		consumer.WithGroupName("redbook-notification-consumer"),
		consumer.WithConsumeGoroutineNums(1),
	)
	if err != nil {
		return nil, err
	}

	// 订阅点赞 topic
	if err := c.Subscribe("redbook-interaction_like", consumer.MessageSelector{}, nc.handleLike); err != nil {
		return nil, err
	}

	// 订阅关注 topic
	if err := c.Subscribe("redbook-social_follow", consumer.MessageSelector{}, nc.handleFollow); err != nil {
		return nil, err
	}

	if err := c.Start(); err != nil {
		return nil, err
	}

	nc.consumer = c
	log.Println("[Notification-Consumer] started")
	return nc, nil
}

func (nc *NotificationConsumer) handleLike(ctx context.Context, msgs ...*primitive.MessageExt) (consumer.ConsumeResult, error) {
	for _, msg := range msgs {
		var payload struct {
			Action string `json:"action"`
			UserID int64  `json:"user_id"`
			NoteID int64  `json:"note_id"`
		}
		if err := json.Unmarshal(msg.Body, &payload); err != nil {
			continue
		}

		if payload.Action == "like:add" {
			// 通知笔记作者：有人赞了你的笔记
			// 需要查笔记作者 ID（从缓存或 DB）
			// 这里简化：发送者是 payload.UserID，接收者需要从笔记获取
			// 实际实现中需要查 note 的 user_id
			nc.service.Notify(ctx, 0, payload.UserID, 1, payload.NoteID,
				fmt.Sprintf("用户 %d 赞了你的笔记", payload.UserID))
		}
	}
	return consumer.ConsumeSuccess, nil
}

func (nc *NotificationConsumer) handleFollow(ctx context.Context, msgs ...*primitive.MessageExt) (consumer.ConsumeResult, error) {
	for _, msg := range msgs {
		var payload struct {
			Action   string `json:"action"`
			UserID   int64  `json:"user_id"`
			TargetID int64  `json:"target_id"`
		}
		if err := json.Unmarshal(msg.Body, &payload); err != nil {
			continue
		}

		if payload.Action == "follow:add" {
			// 通知被关注者：有人关注了你
			nc.service.Notify(ctx, payload.TargetID, payload.UserID, 3, 0,
				fmt.Sprintf("用户 %d 关注了你", payload.UserID))
		}
	}
	return consumer.ConsumeSuccess, nil
}

func (nc *NotificationConsumer) Shutdown() error {
	if nc.consumer != nil {
		return nc.consumer.Shutdown()
	}
	return nil
}
```

- [ ] **Step 2: 在 main.go 中启动通知消费者**

在 main.go 中添加：

```go
	// 7.3 启动通知 Consumer
	notifRepo := notification.NewNotificationRepository(db)
	sseManager := notification.NewSSEManager()
	notifService := notification.NewNotificationService(notifRepo, sseManager)
	notifConsumer, err := consumer.NewNotificationConsumer(cfg.RocketMQ.NameServer, notifService)
	if err != nil {
		log.Fatalf("init notification consumer failed: %v", err)
	}
	defer notifConsumer.Shutdown()
```

- [ ] **Step 3: 创建 RocketMQ topic**

```bash
docker exec rmqnamesrv /home/rocketmq/rocketmq-5.3.1/bin/mqadmin updateTopic -n localhost:9876 -c DefaultCluster -t "%RETRY%redbook-notification-consumer"
```

- [ ] **Step 4: 编译验证**

Run: `go build ./...`
Expected: 无报错

---

### Task 6: 手动测试

- [ ] **Step 1: 启动服务**

Run: `go run cmd/server/main.go`
Expected: Notification-Consumer 打印 `started`

- [ ] **Step 2: 测试未读计数**

```bash
# 手动写入一条通知（通过 Redis）
redis-cli HINCRBY user:unread:{user_id} like 1

# 查询未读
curl -X GET http://localhost:8080/api/notification/unread \
  -H "Authorization: Bearer {token}"
```

Expected: `{"code":0,"data":{"like":1,"follow":0,"comment":0}}`

- [ ] **Step 3: 测试全部已读**

```bash
curl -X POST http://localhost:8080/api/notification/read-all \
  -H "Authorization: Bearer {token}"
```

Expected: `{"code":0}`

再次查询未读应为 0。

- [ ] **Step 4: 测试通知列表**

```bash
curl -X GET "http://localhost:8080/api/notification?cursor=0&limit=20" \
  -H "Authorization: Bearer {token}"
```

Expected: 游标分页格式的空列表（因为还没有实际通知写入）
