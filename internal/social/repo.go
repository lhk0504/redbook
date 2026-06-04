package social

import (
	"context"
	"errors"
	"time"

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

// RestoreFollow 恢复已取关的记录（is_deleted=1 → 0）。
// 返回受影响的行数（0 表示没有可恢复的记录）。
func (r *SocialRepository) RestoreFollow(ctx context.Context, userID, followedID int64) (int64, error) {
	result := r.db.WithContext(ctx).
		Model(&Follow{}).
		Where("user_id = ? AND followed_id = ? AND is_deleted = 1", userID, followedID).
		Updates(map[string]interface{}{"is_deleted": 0, "updated_at": time.Now()})
	return result.RowsAffected, result.Error
}

// QueryFollow 查询关注记录（未删除的）。
// 返回 nil, nil 表示不存在（不视为错误）。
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
		Limit(limit + 1)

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
// 返回 nil, nil 表示不存在。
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

// UpdateFollowCount 更新关注数（delta 为正数加，负数减）。
func (r *SocialRepository) UpdateFollowCount(ctx context.Context, userID int64, delta int) error {
	return r.db.WithContext(ctx).
		Model(&UserCount{}).
		Where("user_id = ?", userID).
		Update("following_count", gorm.Expr("GREATEST(following_count + ?, 0)", delta)).Error
}

// UpdateFollowerCount 更新粉丝数（delta 为正数加，负数减）。
func (r *SocialRepository) UpdateFollowerCount(ctx context.Context, userID int64, delta int) error {
	return r.db.WithContext(ctx).
		Model(&UserCount{}).
		Where("user_id = ?", userID).
		Update("follower_count", gorm.Expr("GREATEST(follower_count + ?, 0)", delta)).Error
}
