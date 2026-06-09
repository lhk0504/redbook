package interaction

import (
	"context"
	_ "embed"
	"encoding/json"
	"fmt"
	"log"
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

//go:embed like_save.lua
var saveLikeLua string

//go:embed like_remove.lua
var removeLikeLua string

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
	saveLikeScript = redis.NewScript(saveLikeLua)
	removeLikeScript = redis.NewScript(removeLikeLua)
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

// GetLikedNotes 获取用户点赞的笔记列表（游标分页）。
func (ls *LikeService) GetLikedNotes(ctx *gin.Context, userID int64, cursor int64, limit int) ([]LikedNoteItem, int64, bool, error) {
	zsetKey := cache.UserLikeNoteZSet(userID)

	var noteIDStrs []string
	var err error

	if cursor > 0 {
		// 游标分页：取 score < cursor 的记录
		noteIDStrs, err = iredis.Client.ZRevRangeByScore(ctx, zsetKey, &redis.ZRangeBy{
			Min:   "-inf",
			Max:   fmt.Sprintf("(%d", cursor),
			Count: int64(limit + 1),
		}).Result()
	} else {
		noteIDStrs, err = iredis.Client.ZRevRange(ctx, zsetKey, 0, int64(limit)).Result()
	}
	if err != nil && err != redis.Nil {
		return nil, 0, false, errcode.ErrRedis
	}

	hasMore := len(noteIDStrs) > limit
	if hasMore {
		noteIDStrs = noteIDStrs[:limit]
	}

	// 批量查笔记详情
	results := make([]LikedNoteItem, 0, len(noteIDStrs))
	for _, idStr := range noteIDStrs {
		noteID, _ := strconv.ParseInt(idStr, 10, 64)
		if noteID == 0 {
			continue
		}

		// 从笔记缓存获取信息
		noteKey := cache.NoteKey(noteID)
		data, err := iredis.Client.HGetAll(ctx, noteKey).Result()
		if err != nil || len(data) == 0 {
			continue
		}

		createdAt, _ := time.Parse(time.RFC3339, data["created_at"])
		var images []string
		json.Unmarshal([]byte(data["images"]), &images)

		results = append(results, LikedNoteItem{
			NoteID:    noteID,
			Title:     data["title"],
			Content:   data["content"],
			Images:    images,
			City:      data["city"],
			CreatedAt: createdAt,
		})
	}

	var nextCursor int64
	if len(results) > 0 {
		nextCursor = results[len(results)-1].NoteID
	}

	return results, nextCursor, hasMore, nil
}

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
