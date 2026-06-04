package interaction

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
	saveLikeScript   *redis.Script
	removeLikeScript *redis.Script
)

// MAX_LIKE_USERS 单篇笔记在 Redis 中保留的最近点赞用户数。
const MAX_LIKE_USERS = 1000

// mqSendMaxRetries MQ 直接发送最大重试次数。
const mqSendMaxRetries = 3

// likeTopic 点赞 MQ topic。
const likeTopic = "redbook-interaction_like"

func init() {
	base := "scripts/lua"
	saveBytes, err := os.ReadFile(base + "/like_save.lua")
	if err != nil {
		panic("load like_save.lua failed: " + err.Error())
	}
	removeBytes, err := os.ReadFile(base + "/like_remove.lua")
	if err != nil {
		panic("load like_remove.lua failed: " + err.Error())
	}
	saveLikeScript = redis.NewScript(string(saveBytes))
	removeLikeScript = redis.NewScript(string(removeBytes))
}

type LikeService struct {
	db   *gorm.DB
	prod producer.Producer
}

func NewLikeService(db *gorm.DB, prod producer.Producer) *LikeService {
	return &LikeService{db: db, prod: prod}
}

// Like 点赞/取消点赞。// action=1 点赞，action=2 取消点赞。
func (ls *LikeService) Like(ctx *gin.Context, req *LikeRequest) (*LikeResponse, error) {
	claims := middleware.GetClaims(ctx)
	if claims == nil {
		return nil, errcode.ErrUnauthorized
	}
	userID := claims.UserID

	switch req.Action {
	case 1:
		return ls.like(ctx, userID, req.NoteID)
	case 2:
		return ls.unlike(ctx, userID, req.NoteID)
	default:
		return nil, errcode.ErrInvalidParam
	}
}

// IsLiked 查询当前用户是否已点赞某笔记。
func (ls *LikeService) IsLiked(ctx *gin.Context, noteID int64) (*LikedResponse, error) {
	claims := middleware.GetClaims(ctx)
	if claims == nil {
		return nil, errcode.ErrUnauthorized
	}

	userLikeKey := cache.UserLikeNoteZSet(claims.UserID)
	score, err := iredis.Client.ZScore(ctx, userLikeKey, fmt.Sprintf("%d", noteID)).Result()
	if err != nil && err != redis.Nil {
		return nil, errcode.ErrRedis
	}

	return &LikedResponse{
		NoteID: noteID,
		Liked:  err != redis.Nil && score > 0,
	}, nil
}

// —— 内部方法 ————————————————————————————————————————————

func (ls *LikeService) like(ctx *gin.Context, userID, noteID int64) (*LikeResponse, error) {
	userLikeKey := cache.UserLikeNoteZSet(userID)
	noteLikeKey := cache.NoteLikeUserSZSet(noteID)
	noteHashKey := cache.NoteKey(noteID)
	authorCountKey := cache.UserCountKey(ls.getNoteAuthorID(ctx, noteID))

	count, err := saveLikeScript.Run(ctx, iredis.Client,
		[]string{userLikeKey, noteLikeKey, noteHashKey, authorCountKey},
		noteID, userID, time.Now().UnixMicro(), MAX_LIKE_USERS,
	).Int64()
	if err != nil {
		return nil, errcode.ErrRedis
	}

	// -1 表示已赞过，操作无效
	if count == -1 {
		return nil, errcode.ErrAlreadyLiked
	}

	ls.sendInteractionMsg(ctx, "like:add", userID, noteID)

	return &LikeResponse{
		NoteID:    noteID,
		Action:    1,
		LikeCount: count,
	}, nil
}

func (ls *LikeService) unlike(ctx *gin.Context, userID, noteID int64) (*LikeResponse, error) {
	userLikeKey := cache.UserLikeNoteZSet(userID)
	noteLikeKey := cache.NoteLikeUserSZSet(noteID)
	noteHashKey := cache.NoteKey(noteID)
	authorCountKey := cache.UserCountKey(ls.getNoteAuthorID(ctx, noteID))

	count, err := removeLikeScript.Run(ctx, iredis.Client,
		[]string{userLikeKey, noteLikeKey, noteHashKey, authorCountKey},
		noteID, userID,
	).Int64()
	if err != nil {
		return nil, errcode.ErrRedis
	}

	// -1 表示未赞过，操作无效
	if count == -1 {
		return nil, errcode.ErrNotLiked
	}

	ls.sendInteractionMsg(ctx, "like:remove", userID, noteID)

	return &LikeResponse{
		NoteID:    noteID,
		Action:    2,
		LikeCount: count,
	}, nil
}

// getNoteAuthorID 从笔记缓存获取作者 ID。
// 缓存 miss 时回源 DB 查询。
func (ls *LikeService) getNoteAuthorID(ctx context.Context, noteID int64) int64 {
	noteKey := cache.NoteKey(noteID)
	uidStr, err := iredis.Client.HGet(ctx, noteKey, "user_id").Result()
	if err == nil {
		if uid, err := strconv.ParseInt(uidStr, 10, 64); err == nil {
			return uid
		}
	}
	// 缓存 miss，回源 DB
	var note struct {
		UserID int64 `gorm:"column:user_id"`
	}
	if err := ls.db.WithContext(ctx).Table("t_note").Where("id = ?", noteID).Select("user_id").Scan(&note).Error; err == nil {
		return note.UserID
	}
	return 0
}

// sendInteractionMsg 发送互动消息到 MQ。
// 策略：先直接发送（重试 mqSendMaxRetries 次），全部失败后写本地消息表兜底。
func (ls *LikeService) sendInteractionMsg(ctx context.Context, action string, userID, noteID int64) {
	payload, _ := json.Marshal(map[string]interface{}{
		"action":  action,
		"user_id": userID,
		"note_id": noteID,
	})
	key := fmt.Sprintf("like:%d:%d", userID, noteID)

	// 1. 直接发 MQ（快速路径，无 DB 写入）
	for i := 0; i < mqSendMaxRetries; i++ {
		if err := ls.prod.Send(ctx, likeTopic, key, string(payload)); err == nil {
			return
		}
	}

	// 2. 全部失败，写本地消息表兜底（慢路径）
	log.Printf("[LikeService] MQ send failed after %d retries, fallback to local message: %s", mqSendMaxRetries, key)
	msg := &mq.LocalMessage{
		ID:          snowflake.GenID(),
		Topic:       likeTopic,
		Key:         key,
		Payload:     string(payload),
		Status:      mq.MsgStatusPending,
		NextRetryAt: time.Now(),
	}
	if err := ls.db.WithContext(ctx).Clauses(clause.OnConflict{DoNothing: true}).Create(msg).Error; err != nil {
		log.Printf("[LikeService] fallback local message failed: %v", err)
	}
}
