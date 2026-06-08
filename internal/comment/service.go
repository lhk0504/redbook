package comment

import (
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
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const commentTopic = "redbook-interaction_comment"

type CommentService struct {
	db   *gorm.DB
	repo *CommentRepository
	prod producer.Producer
}

func NewCommentService(db *gorm.DB, repo *CommentRepository, prod producer.Producer) *CommentService {
	return &CommentService{db: db, repo: repo, prod: prod}
}

func (s *CommentService) CreateComment(ctx *gin.Context, req *CreateCommentRequest) (*CommentResponse, error) {
	claims := middleware.GetClaims(ctx)
	if claims == nil {
		return nil, errcode.ErrUnauthorized
	}

	noteID, err := req.GetNoteID()
	if err != nil {
		return nil, errcode.ErrInvalidParam
	}

	c := NewComment(noteID, claims.UserID, 0, 0, 0, req.Content)

	if err := s.repo.Create(ctx, c); err != nil {
		return nil, errcode.ErrDB
	}

	// 写入 Redis 缓存
	s.cacheComment(ctx, c)

	// 发 MQ
	s.sendCommentMsg(ctx, "comment:add", c)

	return toResponse(c), nil
}

func (s *CommentService) ReplyComment(ctx *gin.Context, parentID int64, req *ReplyCommentRequest) (*CommentResponse, error) {
	claims := middleware.GetClaims(ctx)
	if claims == nil {
		return nil, errcode.ErrUnauthorized
	}

	parent, err := s.repo.GetByID(ctx, fmt.Sprintf("%d", parentID))
	if err != nil || parent == nil {
		return nil, errcode.ErrCommentNotFound
	}

	rootID := parent.ParentID
	if rootID == 0 {
		rootID = parentID
	}

	c := NewComment(parent.NoteID, claims.UserID, rootID, parentID, parent.UserID, req.Content)

	if err := s.repo.Create(ctx, c); err != nil {
		return nil, errcode.ErrDB
	}

	s.sendCommentMsg(ctx, "comment:add", c)

	return toResponse(c), nil
}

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
		results = append(results, toResponse(&comments[i]))
	}

	var nextCursor string
	if len(comments) > 0 {
		nextCursor = comments[len(comments)-1].ID
	}

	return results, nextCursor, hasMore, nil
}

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
		results = append(results, toResponse(&comments[i]))
	}

	var nextCursor string
	if len(comments) > 0 {
		nextCursor = comments[len(comments)-1].ID
	}

	return results, nextCursor, hasMore, nil
}

func (s *CommentService) DeleteComment(ctx *gin.Context, commentID string) error {
	claims := middleware.GetClaims(ctx)
	if claims == nil {
		return errcode.ErrUnauthorized
	}

	if err := s.repo.SoftDelete(ctx, commentID, claims.UserID); err != nil {
		return errcode.ErrDB
	}

	s.sendCommentMsg(ctx, "comment:remove", &Comment{ID: commentID, NoteID: 0, UserID: claims.UserID})
	return nil
}

func (s *CommentService) cacheComment(ctx *gin.Context, c *Comment) {
	if c.ParentID != 0 {
		return
	}
	key := cache.NoteCommentsKey(c.NoteID)
	iredis.Client.ZAdd(ctx, key, redis.Z{
		Score:  float64(c.CreatedAt.UnixMicro()),
		Member: c.ID,
	})
	iredis.Client.ZRemRangeByRank(ctx, key, 0, -(cache.NoteCommentsMaxLen + 1))
}

func (s *CommentService) sendCommentMsg(ctx *gin.Context, action string, c *Comment) {
	payload, _ := json.Marshal(map[string]interface{}{
		"action":     action,
		"comment_id": c.ID,
		"note_id":    c.NoteID,
		"user_id":    c.UserID,
		"reply_uid":  c.ReplyUID,
	})
	key := fmt.Sprintf("comment:%s", c.ID)

	for i := 0; i < 3; i++ {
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

func toResponse(c *Comment) *CommentResponse {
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
