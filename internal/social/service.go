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
		return nil, errcode.ErrUserNotFound
	}

	// 2. DB 同步写入（先尝试恢复已取关记录，再尝试新建）
	restored, err := s.repo.RestoreFollow(ctx, myUserID, targetUserID)
	if err != nil {
		return nil, errcode.ErrDB
	}
	if restored == 0 {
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
	if err := s.repo.UpdateFollowDeleted(ctx, myUserID, targetUserID); err != nil {
		return nil, errcode.ErrDB
	}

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

	// Layer 3: DB 兜底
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
