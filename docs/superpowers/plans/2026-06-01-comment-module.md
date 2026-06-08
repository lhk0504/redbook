# 评论模块（MongoDB）Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** 使用 MongoDB 实现评论模块，支持楼中楼回复、评论列表查询、删除评论，配合 Redis 缓存和 MQ 异步计数更新。

**Architecture:** 评论数据存储在 MongoDB，一级评论列表缓存在 Redis ZSet（热数据），子评论直接查 MongoDB。评论计数通过 MQ 异步更新到 Redis + MySQL。发表评论时同步写 MongoDB，异步发 MQ 更新计数 + 通知。

**Tech Stack:** MongoDB (mongo-driver/v2), Gin, Redis (ZSet + Hash), RocketMQ, Snowflake ID

---

## MongoDB 文档结构

```json
{
  "_id": "319310987851206656",
  "note_id": 319310871752871936,
  "user_id": 319310871752871936,
  "parent_id": 0,
  "reply_to": 0,
  "reply_uid": 0,
  "content": "好看！",
  "status": 1,
  "like_count": 0,
  "created_at": "2026-06-01T12:00:00Z",
  "updated_at": "2026-06-01T12:00:00Z"
}
```

## Redis 缓存设计

| Key | 类型 | 说明 |
|-----|------|------|
| `note:comments:{note_id}` | ZSet | 笔记一级评论（score=时间戳，最近 100 条） |
| `note:{note_id}` Hash | Hash | comment_count 字段（已有） |

## File Map

| 文件 | 操作 | 职责 |
|------|------|------|
| `config/config.go` | Modify | 新增 MongoDB 配置 |
| `config/config.dev.yaml` | Modify | 新增 MongoDB 连接信息 |
| `internal/pkg/mongodb/mongodb.go` | Create | MongoDB 连接初始化 |
| `internal/pkg/cache/key.go` | Modify | 新增评论缓存 key |
| `internal/comment/entity.go` | Create | 评论文档结构体 |
| `internal/comment/dto.go` | Create | 请求/响应结构体 |
| `internal/comment/repo.go` | Create | MongoDB 数据访问层 |
| `internal/comment/service.go` | Create | 业务逻辑层 |
| `internal/comment/handler.go` | Create | HTTP 处理层 |
| `internal/mq/consumer/comment_consumer.go` | Create | 评论计数消费者 |
| `internal/http/router.go` | Modify | 注册评论路由 |
| `cmd/server/main.go` | Modify | 初始化 MongoDB + 评论消费者 |

---

### Task 1: MongoDB 配置 + 连接初始化

**Files:**
- Modify: `config/config.go`
- Modify: `config/config.dev.yaml`
- Create: `internal/pkg/mongodb/mongodb.go`

- [ ] **Step 1: 在 config.go 中添加 MongoDB 配置**

在 `Config` struct 中添加 `Mongo MongoDBConfig` 字段，然后添加：

```go
// MongoDBConfig MongoDB 连接配置
type MongoDBConfig struct {
	URI      string `mapstructure:"uri"`       // 连接 URI，如 mongodb://localhost:27017
	Database string `mapstructure:"database"`  // 数据库名
}
```

- [ ] **Step 2: 在 config.dev.yaml 中添加 MongoDB 配置**

```yaml
mongodb:
  uri: mongodb://localhost:27017
  database: redbook
```

- [ ] **Step 3: 创建 internal/pkg/mongodb/mongodb.go**

```go
package mongodb

import (
	"context"
	"fmt"
	"time"

	"redbook/config"

	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

// DB 全局 MongoDB 数据库实例。
var DB *mongo.Database

// Init 初始化 MongoDB 连接。
func Init(cfg *config.MongoDBConfig) error {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	client, err := mongo.Connect(options.Client().ApplyURI(cfg.URI))
	if err != nil {
		return fmt.Errorf("connect mongodb: %w", err)
	}

	// 测试连通性
	if err := client.Ping(ctx, nil); err != nil {
		return fmt.Errorf("ping mongodb: %w", err)
	}

	DB = client.Database(cfg.Database)
	fmt.Println("mongodb connected")
	return nil
}
```

- [ ] **Step 4: 编译验证**

Run: `go build ./...`
Expected: 无报错

---

### Task 2: 缓存 Key + 评论实体 + DTO

**Files:**
- Modify: `internal/pkg/cache/key.go`
- Create: `internal/comment/entity.go`
- Create: `internal/comment/dto.go`

- [ ] **Step 1: 在 cache/key.go 中添加评论缓存 key**

```go
// NoteCommentsKey 笔记一级评论缓存 ZSet key。
// 格式：note:comments:{note_id}
// score = 评论时间戳，member = 评论 ID
// 缓存最近 100 条一级评论。
const NoteCommentsMaxLen = 100

func NoteCommentsKey(noteID int64) string {
	return fmt.Sprintf("note:comments:%d", noteID)
}
```

- [ ] **Step 2: 创建 internal/comment/entity.go**

```go
package comment

import "time"

// Comment 评论文档结构（MongoDB）。
type Comment struct {
	ID        string    `bson:"_id"       json:"id"`         // Snowflake ID 字符串
	NoteID    int64     `bson:"note_id"   json:"note_id"`    // 所属笔记 ID
	UserID    int64     `bson:"user_id"   json:"user_id"`    // 评论者 ID
	ParentID  int64     `bson:"parent_id" json:"parent_id"`  // 根评论 ID，0=一级评论
	ReplyTo   int64     `bson:"reply_to"  json:"reply_to"`   // 回复目标评论 ID
	ReplyUID  int64     `bson:"reply_uid" json:"reply_uid"`  // 回复目标用户 ID
	Content   string    `bson:"content"   json:"content"`    // 评论内容
	Status    int8      `bson:"status"    json:"status"`     // 1正常 2删除
	LikeCount int64     `bson:"like_count" json:"like_count"` // 点赞数
	CreatedAt time.Time `bson:"created_at" json:"created_at"`
	UpdatedAt time.Time `bson:"updated_at" json:"updated_at"`
}
```

- [ ] **Step 3: 创建 internal/comment/dto.go**

```go
package comment

// CreateCommentRequest 发表评论请求。
type CreateCommentRequest struct {
	NoteID  int64  `json:"note_id"  binding:"required"`          // 笔记 ID
	Content string `json:"content"  binding:"required,max=1000"` // 评论内容
}

// ReplyCommentRequest 回复评论请求。
type ReplyCommentRequest struct {
	Content string `json:"content" binding:"required,max=1000"` // 回复内容
}

// CommentResponse 评论响应。
type CommentResponse struct {
	ID             string              `json:"id"`
	NoteID         int64               `json:"note_id"`
	UserID         int64               `json:"user_id"`
	ParentID       int64               `json:"parent_id"`
	ReplyTo        int64               `json:"reply_to"`
	ReplyUID       int64               `json:"reply_uid"`
	Content        string              `json:"content"`
	LikeCount      int64               `json:"like_count"`
	CreatedAt      string              `json:"created_at"`
	AuthorUID      string              `json:"author_uid"`
	AuthorNickname string              `json:"author_nickname"`
	AuthorAvatar   string              `json:"author_avatar"`
	Replies        []*CommentResponse  `json:"replies,omitempty"` // 子评论（楼中楼）
}
```

- [ ] **Step 4: 编译验证**

Run: `go build ./...`
Expected: 无报错

---

### Task 3: MongoDB 数据访问层

**Files:**
- Create: `internal/comment/repo.go`

- [ ] **Step 1: 创建 repo.go**

```go
package comment

import (
	"context"
	"time"

	"redbook/internal/pkg/mongodb"
	"redbook/internal/pkg/snowflake"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

type CommentRepository struct {
	coll *mongo.Collection
}

func NewCommentRepository() *CommentRepository {
	return &CommentRepository{
		coll: mongodb.DB.Collection("comments"),
	}
}

// Create 创建评论。
func (r *CommentRepository) Create(ctx context.Context, c *Comment) error {
	_, err := r.coll.InsertOne(ctx, c)
	return err
}

// GetByID 根据 ID 查询评论。
func (r *CommentRepository) GetByID(ctx context.Context, id string) (*Comment, error) {
	var c Comment
	err := r.coll.FindOne(ctx, bson.M{"_id": id}).Decode(&c)
	if err == mongo.ErrNoDocuments {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &c, nil
}

// ListByNoteID 查询笔记的一级评论（游标分页）。
func (r *CommentRepository) ListByNoteID(ctx context.Context, noteID int64, cursor string, limit int) ([]Comment, error) {
	filter := bson.M{
		"note_id":   noteID,
		"parent_id": 0,
		"status":    1,
	}
	if cursor != "" {
		// 用 created_at 作为游标（cursor 是上一页最后一条的 ID）
		lastComment, err := r.GetByID(ctx, cursor)
		if err == nil && lastComment != nil {
			filter["created_at"] = bson.M{"$lt": lastComment.CreatedAt}
		}
	}

	opts := options.Find().
		SetSort(bson.D{{Key: "created_at", Value: -1}}).
		SetLimit(int64(limit + 1))

	cursor_result, err := r.coll.Find(ctx, filter, opts)
	if err != nil {
		return nil, err
	}
	defer cursor_result.Close(ctx)

	var comments []Comment
	if err := cursor_result.All(ctx, &comments); err != nil {
		return nil, err
	}
	return comments, nil
}

// ListByParentID 查询根评论下的子评论（楼中楼）。
func (r *CommentRepository) ListByParentID(ctx context.Context, parentID int64, cursor string, limit int) ([]Comment, error) {
	filter := bson.M{
		"parent_id": parentID,
		"status":    1,
	}
	if cursor != "" {
		lastComment, err := r.GetByID(ctx, cursor)
		if err == nil && lastComment != nil {
			filter["created_at"] = bson.M{"$lt": lastComment.CreatedAt}
		}
	}

	opts := options.Find().
		SetSort(bson.D{{Key: "created_at", Value: 1}}). // 子评论按时间正序
		SetLimit(int64(limit + 1))

	cursor_result, err := r.coll.Find(ctx, filter, opts)
	if err != nil {
		return nil, err
	}
	defer cursor_result.Close(ctx)

	var comments []Comment
	if err := cursor_result.All(ctx, &comments); err != nil {
		return nil, err
	}
	return comments, nil
}

// SoftDelete 软删除评论（设置 status=2）。
func (r *CommentRepository) SoftDelete(ctx context.Context, id string, userID int64) error {
	result, err := r.coll.UpdateOne(ctx,
		bson.M{"_id": id, "user_id": userID, "status": 1},
		bson.M{"$set": bson.M{"status": 2, "updated_at": time.Now()}},
	)
	if err != nil {
		return err
	}
	if result.MatchedCount == 0 {
		return mongo.ErrNoDocuments
	}
	return nil
}

// CountByNoteID 统计笔记的评论数。
func (r *CommentRepository) CountByNoteID(ctx context.Context, noteID int64) (int64, error) {
	count, err := r.coll.CountDocuments(ctx, bson.M{"note_id": noteID, "status": 1})
	return count, err
}

// BatchGetByIDs 批量查询评论。
func (r *CommentRepository) BatchGetByIDs(ctx context.Context, ids []string) ([]Comment, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	cursor, err := r.coll.Find(ctx, bson.M{"_id": bson.M{"$in": ids}})
	if err != nil {
		return nil, err
	}
	defer cursor.Close(ctx)

	var comments []Comment
	if err := cursor.All(ctx, &comments); err != nil {
		return nil, err
	}
	return comments, nil
}

// CreateIndexes 创建 MongoDB 索引。
func (r *CommentRepository) CreateIndexes(ctx context.Context) error {
	indexes := []mongo.IndexModel{
		{Keys: bson.D{{Key: "note_id", Value: 1}, {Key: "parent_id", Value: 1}, {Key: "created_at", Value: -1}}},
		{Keys: bson.D{{Key: "user_id", Value: 1}, {Key: "created_at", Value: -1}}},
		{Keys: bson.D{{Key: "parent_id", Value: 1}, {Key: "created_at", Value: 1}}},
	}
	_, err := r.coll.Indexes().CreateMany(ctx, indexes)
	return err
}

// NewCommentFromSnowflake 创建评论（使用 Snowflake ID）。
func NewCommentFromSnowflake(noteID, userID, parentID, replyTo, replyUID int64, content string) *Comment {
	now := time.Now()
	return &Comment{
		ID:        fmt.Sprintf("%d", snowflake.GenID()),
		NoteID:    noteID,
		UserID:    userID,
		ParentID:  parentID,
		ReplyTo:   replyTo,
		ReplyUID:  replyUID,
		Content:   content,
		Status:    1,
		LikeCount: 0,
		CreatedAt: now,
		UpdatedAt: now,
	}
}
```

- [ ] **Step 2: 编译验证**

Run: `go build ./internal/comment/...`
Expected: 无报错

---

### Task 4: 业务逻辑层

**Files:**
- Create: `internal/comment/service.go`

- [ ] **Step 1: 创建 service.go**

```go
package comment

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
	"redbook/internal/pkg/snowflake"
	iredis "redbook/internal/pkg/redis"

	"github.com/gin-gonic/gin"
	"github.com/redis/go-redis/v9"
)

const (
	commentTopic    = "redbook-interaction_comment"
	mqSendMaxRetries = 3
)

type CommentService struct {
	repo      *CommentRepository
	prod      producer.Producer
}

func NewCommentService(repo *CommentRepository, prod producer.Producer) *CommentService {
	return &CommentService{repo: repo, prod: prod}
}

// CreateComment 发表一级评论。
func (s *CommentService) CreateComment(ctx *gin.Context, req *CreateNoteRequest) (*CommentResponse, error) {
	claims := middleware.GetClaims(ctx)
	if claims == nil {
		return nil, errcode.ErrUnauthorized
	}

	c := &Comment{
		ID:        fmt.Sprintf("%d", snowflake.GenID()),
		NoteID:    req.NoteID,
		UserID:    claims.UserID,
		ParentID:  0,
		ReplyTo:   0,
		ReplyUID:  0,
		Content:   req.Content,
		Status:    1,
		LikeCount: 0,
		CreatedAt: time.Now(),
		UpdatedAt: time.Now(),
	}

	if err := s.repo.Create(ctx, c); err != nil {
		return nil, errcode.ErrDB
	}

	// 写入 Redis 缓存
	s.cacheComment(ctx, c)

	// 发 MQ 异步更新计数 + 通知
	s.sendCommentMsg(ctx, "comment:add", c)

	return s.toResponse(c), nil
}

// ReplyComment 回复评论（楼中楼）。
func (s *CommentService) ReplyComment(ctx *gin.Context, parentID int64, req *ReplyCommentRequest) (*CommentResponse, error) {
	claims := middleware.GetClaims(ctx)
	if claims == nil {
		return nil, errcode.ErrUnauthorized
	}

	// 查询父评论
	parent, err := s.repo.GetByID(ctx, fmt.Sprintf("%d", parentID))
	if err != nil || parent == nil {
		return nil, errcode.ErrCommentNotFound
	}

	// 根评论 ID（如果父评论本身就是根，则 parentID 就是根）
	rootID := parent.ParentID
	if rootID == 0 {
		rootID = parentID
	}

	c := &Comment{
		ID:        fmt.Sprintf("%d", snowflake.GenID()),
		NoteID:    parent.NoteID,
		UserID:    claims.UserID,
		ParentID:  rootID,
		ReplyTo:   parentID,
		ReplyUID:  parent.UserID,
		Content:   req.Content,
		Status:    1,
		LikeCount: 0,
		CreatedAt: time.Now(),
		UpdatedAt: time.Now(),
	}

	if err := s.repo.Create(ctx, c); err != nil {
		return nil, errcode.ErrDB
	}

	s.sendCommentMsg(ctx, "comment:add", c)

	return s.toResponse(c), nil
}

// ListComments 查询笔记的一级评论列表。
func (s *CommentService) ListComments(ctx *gin.Context, noteID int64, cursor string, limit int) ([]*CommentResponse, string, bool, error) {
	comments, err := s.repo.ListByNoteID(ctx, noteID, cursor, limit)
	if err != nil {
		return nil, "", false, errcode.ErrDB
	}

	hasMore := len(comments) > limit
	if hasMore {
		comments = comments[:limit]
	}

	results := make([]*CommentResponse, 0, len(comments))
	for i := range comments {
		results = append(results, s.toResponse(&comments[i]))
	}

	var nextCursor string
	if len(comments) > 0 {
		nextCursor = comments[len(comments)-1].ID
	}

	return results, nextCursor, hasMore, nil
}

// ListReplies 查询根评论下的子评论。
func (s *CommentService) ListReplies(ctx *gin.Context, parentID int64, cursor string, limit int) ([]*CommentResponse, string, bool, error) {
	comments, err := s.repo.ListByParentID(ctx, parentID, cursor, limit)
	if err != nil {
		return nil, "", false, errcode.ErrDB
	}

	hasMore := len(comments) > limit
	if hasMore {
		comments = comments[:limit]
	}

	results := make([]*CommentResponse, 0, len(comments))
	for i := range comments {
		results = append(results, s.toResponse(&comments[i]))
	}

	var nextCursor string
	if len(comments) > 0 {
		nextCursor = comments[len(comments)-1].ID
	}

	return results, nextCursor, hasMore, nil
}

// DeleteComment 删除评论（软删除）。
func (s *CommentService) DeleteComment(ctx *gin.Context, commentID string) error {
	claims := middleware.GetClaims(ctx)
	if claims == nil {
		return errcode.ErrUnauthorized
	}

	if err := s.repo.SoftDelete(ctx, commentID, claims.UserID); err != nil {
		return errcode.ErrDB
	}

	// 发 MQ 异步更新计数
	s.sendCommentMsg(ctx, "comment:remove", &Comment{ID: commentID, UserID: claims.UserID})

	return nil
}

// —— 内部方法 ————————————————————————————————————————————

func (s *CommentService) cacheComment(ctx *gin.Context, c *Comment) {
	if c.ParentID != 0 {
		return // 只缓存一级评论
	}
	key := cache.NoteCommentsKey(c.NoteID)
	iredis.Client.ZAdd(ctx, key, redis.Z{
		Score:  float64(c.CreatedAt.UnixMicro()),
		Member: c.ID,
	})
	// 裁剪至最近 N 条
	iredis.Client.ZRemRangeByRank(ctx, key, 0, -(cache.NoteCommentsMaxLen + 1))
}

func (s *CommentService) sendCommentMsg(ctx *gin.Context, action string, c *Comment) {
	payload, _ := json.Marshal(map[string]interface{}{
		"action":    action,
		"comment_id": c.ID,
		"note_id":   c.NoteID,
		"user_id":   c.UserID,
		"parent_id": c.ParentID,
		"reply_uid": c.ReplyUID,
	})
	key := fmt.Sprintf("comment:%s", c.ID)

	for i := 0; i < mqSendMaxRetries; i++ {
		if err := s.prod.Send(ctx, commentTopic, key, string(payload)); err == nil {
			return
		}
	}

	log.Printf("[CommentService] MQ send failed, fallback to local message: %s", key)
	msg := &mq.LocalMessage{
		ID:          snowflake.GenID(),
		Topic:       commentTopic,
		Key:         key,
		Payload:     string(payload),
		Status:      mq.MsgStatusPending,
		NextRetryAt: time.Now(),
	}
	s.db.WithContext(ctx).Clauses(clause.OnConflict{DoNothing: true}).Create(msg)
}

func (s *CommentService) toResponse(c *Comment) *CommentResponse {
	return &CommentResponse{
		ID:        c.ID,
		NoteID:    c.NoteID,
		UserID:    c.UserID,
		ParentID:  c.ParentID,
		ReplyTo:   c.ReplyTo,
		ReplyUID:  c.ReplyUID,
		Content:   c.Content,
		LikeCount: c.LikeCount,
		CreatedAt: c.CreatedAt.Format(time.RFC3339),
	}
}
```

需要在 import 中添加 `"gorm.io/gorm/clause"` 和 `"gorm.io/gorm"`。

- [ ] **Step 2: 编译验证**

Run: `go build ./internal/comment/...`
Expected: 无报错

---

### Task 5: Handler + 路由注册

**Files:**
- Create: `internal/comment/handler.go`
- Modify: `internal/http/router.go`
- Modify: `cmd/server/main.go`

- [ ] **Step 1: 创建 handler.go**

```go
package comment

import (
	"strconv"

	"redbook/internal/pkg/errcode"
	"redbook/internal/pkg/response"

	"github.com/gin-gonic/gin"
)

type CommentHandler struct {
	service *CommentService
}

func NewCommentHandler(service *CommentService) *CommentHandler {
	return &CommentHandler{service: service}
}

// CreateComment 发表评论。
//
//	POST /api/comment
//	Body: { "note_id": 123, "content": "好看！" }
func (h *CommentHandler) CreateComment(c *gin.Context) {
	var req CreateCommentRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.ErrorWithMsg(c, errcode.ErrInvalidParam, err.Error())
		return
	}

	resp, err := h.service.CreateComment(c, &req)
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

// ReplyComment 回复评论。
//
//	POST /api/comment/:id/reply
//	Body: { "content": "回复内容" }
func (h *CommentHandler) ReplyComment(c *gin.Context) {
	parentID, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		response.ErrorWithMsg(c, errcode.ErrInvalidParam, "invalid comment id")
		return
	}

	var req ReplyCommentRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.ErrorWithMsg(c, errcode.ErrInvalidParam, err.Error())
		return
	}

	resp, err := h.service.ReplyComment(c, parentID, &req)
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

// ListComments 评论列表。
//
//	GET /api/note/:id/comments?cursor=&limit=20
func (h *CommentHandler) ListComments(c *gin.Context) {
	noteID, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		response.ErrorWithMsg(c, errcode.ErrInvalidParam, "invalid note id")
		return
	}

	cursor := c.DefaultQuery("cursor", "")
	limit, _ := strconv.Atoi(c.DefaultQuery("limit", "20"))
	if limit <= 0 || limit > 50 {
		limit = 20
	}

	comments, nextCursor, hasMore, err := h.service.ListComments(c, noteID, cursor, limit)
	if err != nil {
		if e, ok := err.(*errcode.Error); ok {
			response.Error(c, e)
		} else {
			response.Error(c, errcode.ErrInternal)
		}
		return
	}

	response.Success(c, gin.H{
		"list":        comments,
		"next_cursor": nextCursor,
		"has_more":    hasMore,
	})
}

// ListReplies 子评论列表。
//
//	GET /api/comment/:id/replies?cursor=&limit=10
func (h *CommentHandler) ListReplies(c *gin.Context) {
	parentID, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		response.ErrorWithMsg(c, errcode.ErrInvalidParam, "invalid comment id")
		return
	}

	cursor := c.DefaultQuery("cursor", "")
	limit, _ := strconv.Atoi(c.DefaultQuery("limit", "10"))
	if limit <= 0 || limit > 50 {
		limit = 10
	}

	replies, nextCursor, hasMore, err := h.service.ListReplies(c, parentID, cursor, limit)
	if err != nil {
		if e, ok := err.(*errcode.Error); ok {
			response.Error(c, e)
		} else {
			response.Error(c, errcode.ErrInternal)
		}
		return
	}

	response.Success(c, gin.H{
		"list":        replies,
		"next_cursor": nextCursor,
		"has_more":    hasMore,
	})
}

// DeleteComment 删除评论。
//
//	DELETE /api/comment/:id
func (h *CommentHandler) DeleteComment(c *gin.Context) {
	commentID := c.Param("id")
	if commentID == "" {
		response.ErrorWithMsg(c, errcode.ErrInvalidParam, "invalid comment id")
		return
	}

	if err := h.service.DeleteComment(c, commentID); err != nil {
		if e, ok := err.(*errcode.Error); ok {
			response.Error(c, e)
		} else {
			response.Error(c, errcode.ErrInternal)
		}
		return
	}

	response.Success(c, nil)
}
```

- [ ] **Step 2: 在 router.go 中注册评论路由**

在 router.go 中添加：

```go
// —— comment 模块 ————————————————————————————————
commentRepo := comment.NewCommentRepository()
commentService := comment.NewCommentService(commentRepo, prod)
commentHandler := comment.NewCommentHandler(commentService)

commentGroup := r.Group("/api/comment")
{
	commentGroup.POST("", middleware.Auth(), commentHandler.CreateComment)         // 发表评论
	commentGroup.POST("/:id/reply", middleware.Auth(), commentHandler.ReplyComment) // 回复评论
	commentGroup.DELETE("/:id", middleware.Auth(), commentHandler.DeleteComment)    // 删除评论
	commentGroup.GET("/:id/replies", commentHandler.ListReplies)                   // 子评论列表
}

// 笔记评论列表（公开接口）
r.GET("/api/note/:id/comments", commentHandler.ListComments)
```

- [ ] **Step 3: 在 main.go 中初始化 MongoDB**

添加 MongoDB 初始化：

```go
// 连接 MongoDB
if err := mongodb.Init(&cfg.MongoDB); err != nil {
	log.Fatalf("connect mongodb failed: %v", err)
}

// 创建评论索引
commentRepo := comment.NewCommentRepository()
if err := commentRepo.CreateIndexes(context.Background()); err != nil {
	log.Fatalf("create comment indexes failed: %v", err)
}
```

- [ ] **Step 4: 编译验证**

Run: `go build ./...`
Expected: 无报错

---

### Task 6: 评论计数消费者

**Files:**
- Create: `internal/mq/consumer/comment_consumer.go`

- [ ] **Step 1: 创建 comment_consumer.go**

```go
package consumer

import (
	"context"
	"encoding/json"
	"fmt"
	"log"

	"redbook/internal/pkg/cache"
	iredis "redbook/internal/pkg/redis"

	"github.com/apache/rocketmq-client-go/v2"
	"github.com/apache/rocketmq-client-go/v2/consumer"
	"github.com/apache/rocketmq-client-go/v2/primitive"
	"github.com/apache/rocketmq-client-go/v2/rlog"
)

// CommentConsumer 评论消费者。
// 监听 redbook-interaction_comment topic，更新笔记评论计数。
type CommentConsumer struct {
	consumer rocketmq.PushConsumer
}

func NewCommentConsumer(nameServer string) (*CommentConsumer, error) {
	cc := &CommentConsumer{}

	rlog.SetLogLevel("warn")

	c, err := rocketmq.NewPushConsumer(
		consumer.WithNameServer([]string{nameServer}),
		consumer.WithGroupName("redbook-comment-consumer"),
		consumer.WithConsumeGoroutineNums(1),
	)
	if err != nil {
		return nil, err
	}

	if err := c.Subscribe("redbook-interaction_comment", consumer.MessageSelector{}, cc.handle); err != nil {
		return nil, err
	}

	if err := c.Start(); err != nil {
		return nil, err
	}

	cc.consumer = c
	log.Println("[Comment-Consumer] started, listening on redbook-interaction_comment")
	return cc, nil
}

func (cc *CommentConsumer) handle(ctx context.Context, msgs ...*primitive.MessageExt) (consumer.ConsumeResult, error) {
	for _, msg := range msgs {
		if err := cc.process(ctx, msg); err != nil {
			log.Printf("[Comment-Consumer] process error: %v", err)
			return consumer.ConsumeRetryLater, nil
		}
	}
	return consumer.ConsumeSuccess, nil
}

func (cc *CommentConsumer) process(ctx context.Context, msg *primitive.MessageExt) error {
	var payload struct {
		Action    string `json:"action"`
		CommentID string `json:"comment_id"`
		NoteID    int64  `json:"note_id"`
		UserID    int64  `json:"user_id"`
		ParentID  int64  `json:"parent_id"`
		ReplyUID  int64  `json:"reply_uid"`
	}
	if err := json.Unmarshal(msg.Body, &payload); err != nil {
		log.Printf("[Comment-Consumer] unmarshal error: %v", err)
		return nil
	}

	noteCountKey := cache.NoteKey(payload.NoteID)

	switch payload.Action {
	case "comment:add":
		// 笔记评论数 +1
		iredis.Client.HIncrBy(ctx, noteCountKey, "comment_count", 1)

		// 如果是回复，通知被回复的用户
		if payload.ReplyUID > 0 && payload.ReplyUID != payload.UserID {
			// 通知逻辑可以在这里实现，或通过另一个 notification topic
			log.Printf("[Comment-Consumer] reply notification: user %d replied to user %d", payload.UserID, payload.ReplyUID)
		}

	case "comment:remove":
		// 笔记评论数 -1
		iredis.Client.HIncrBy(ctx, noteCountKey, "comment_count", -1)

	default:
		log.Printf("[Comment-Consumer] unknown action: %s", payload.Action)
	}
	return nil
}

func (cc *CommentConsumer) Shutdown() error {
	if cc.consumer != nil {
		return cc.consumer.Shutdown()
	}
	return nil
}
```

- [ ] **Step 2: 在 main.go 中启动评论消费者**

```go
// 启动评论 Consumer
commentConsumer, err := consumer.NewCommentConsumer(cfg.RocketMQ.NameServer)
if err != nil {
	log.Fatalf("init comment consumer failed: %v", err)
}
defer commentConsumer.Shutdown()
```

- [ ] **Step 3: 创建 RocketMQ topic**

```bash
docker exec rmqnamesrv /home/rocketmq/rocketmq-5.3.1/bin/mqadmin updateTopic -n localhost:9876 -c DefaultCluster -t redbook-interaction_comment
docker exec rmqnamesrv /home/rocketmq/rocketmq-5.3.1/bin/mqadmin updateTopic -n localhost:9876 -c DefaultCluster -t "%RETRY%redbook-comment-consumer"
```

- [ ] **Step 4: 编译验证**

Run: `go build ./...`
Expected: 无报错

- [ ] **Step 5: 提交**

```bash
git add -A && git commit -m "feat(comment): implement comment module with MongoDB"
```

---

### Task 7: 手动测试

- [ ] **Step 1: 启动 MongoDB**

```bash
docker run -d --name mongodb -p 27017:27017 mongo:7
```

- [ ] **Step 2: 启动服务**

Run: `go run cmd/server/main.go`
Expected: mongodb connected, Comment-Consumer started

- [ ] **Step 3: 测试发表评论**

```bash
curl -X POST http://localhost:8080/api/comment \
  -H "Authorization: Bearer {token}" \
  -H "Content-Type: application/json" \
  -d '{"note_id": 319310987851206656, "content": "好看！"}'
```

Expected: `{"code":0,"data":{"id":"...","note_id":...,"content":"好看！",...}}`

- [ ] **Step 4: 测试评论列表**

```bash
curl -X GET "http://localhost:8080/api/note/319310987851206656/comments?limit=20"
```

Expected: 评论列表（游标分页格式）
