// Package social 社交模块：关注、取关、粉丝列表、拉黑。
//
// 包含实体：
//   - t_follow     关注表
//   - t_blacklist  黑名单表
//
// 数据访问：
//   - MySQL：关注/拉黑记录的创建与删除
//   - Redis：关注集合（user:following:{uid} Set）、黑名单集合（user:blacklist:{uid} Set）
//   - MQ：follow_event topic 异步更新计数、回填 Feed、发送通知
//
// 设计要点：
//   - 关注和拉黑均为幂等操作（DB 唯一索引兜底）
//   - 拉黑后互不可见：Feed 返回前过滤黑名单用户笔记、评论也需过滤
//   - 互关好友 = 关注列表 ∩ 粉丝列表
package social

import (
	"time"
)

// Follow 关注记录，映射 t_follow 表。
// uk_user_followed 唯一索引防止重复关注。
type Follow struct {
	ID         int64     `gorm:"column:id;primaryKey"                                               json:"id"`
	UserID     int64     `gorm:"column:user_id;uniqueIndex:uk_user_followed;not null"               json:"user_id"`     // 关注者 ID（主动关注的人）
	FollowedID int64     `gorm:"column:followed_id;uniqueIndex:uk_user_followed;index:idx_followed;not null" json:"followed_id"` // 被关注者 ID
	CreatedAt  time.Time `gorm:"column:created_at;autoCreateTime"                                   json:"created_at"`
}

func (Follow) TableName() string {
	return "t_follow"
}

// Blacklist 黑名单记录，映射 t_blacklist 表。
// uk_user_blocked 唯一索引防止重复拉黑。
// 拉黑后双方互不可见，且被拉黑者的内容不出现在推荐中。
type Blacklist struct {
	ID        int64     `gorm:"column:id;primaryKey"                                               json:"id"`
	UserID    int64     `gorm:"column:user_id;uniqueIndex:uk_user_blocked;not null"                json:"user_id"`    // 拉黑者 ID（主动拉黑的人）
	BlockedID int64     `gorm:"column:blocked_id;uniqueIndex:uk_user_blocked;index:idx_blocked;not null" json:"blocked_id"` // 被拉黑者 ID
	CreatedAt time.Time `gorm:"column:created_at;autoCreateTime"                                   json:"created_at"`
}

func (Blacklist) TableName() string {
	return "t_blacklist"
}
