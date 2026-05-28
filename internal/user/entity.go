// Package user 用户模块：注册、登录、认证、个人资料管理。
//
// 包含实体：t_user（用户基础信息）、t_user_count（用户维度计数）。
//
// 数据访问：
//   - MySQL：用户资料 CURD、计数持久化
//   - Redis：用户信息缓存（user:{id} Hash）、计数缓存（user:count:{user_id} Hash）、
//            验证码存储（sms:code:{phone} String、sms:limit:{phone} String）
package user

import (
	"time"
)

// User 用户基础信息，映射 t_user 表。
// 主键为 Snowflake ID，对外展示使用 uid（小红书号）。
// GORM 软删除通过 deleted_at 实现。
type User struct {
	ID        int64      `gorm:"column:id;primaryKey"                        json:"id"`
	UID       string     `gorm:"column:uid;uniqueIndex;size:32;not null"     json:"uid"`       // 小红书号，注册时随机生成
	Nickname  string     `gorm:"column:nickname;size:64;default:''"          json:"nickname"`  // 昵称
	Avatar    string     `gorm:"column:avatar;size:512;default:''"           json:"avatar"`    // 头像 URL（MinIO object key）
	Gender    int8       `gorm:"column:gender;default:0"                     json:"gender"`    // 0未知 1男 2女
	Birthday  *string    `gorm:"column:birthday;type:date"                   json:"birthday"`  // 生日（指针类型以区分 NULL 和空字符串）
	Bio       string     `gorm:"column:bio;size:255;default:''"              json:"bio"`       // 个人简介
	Phone     string     `gorm:"column:phone;uniqueIndex;size:20;not null"   json:"-"`        // 手机号（json:"-" 不返回给前端）
	Password  string     `gorm:"column:password;size:128;default:''"         json:"-"`        // bcrypt 加密（json:"-" 不返回给前端）
	Status    int8       `gorm:"column:status;default:1"                     json:"status"`    // 1正常 2禁用 3注销
	CreatedAt time.Time  `gorm:"column:created_at;autoCreateTime"            json:"created_at"`
	UpdatedAt time.Time  `gorm:"column:updated_at;autoUpdateTime"            json:"updated_at"`
	DeletedAt *time.Time `gorm:"column:deleted_at;index"                     json:"-"`        // GORM 软删除
}

func (User) TableName() string {
	return "t_user"
}

// UserCount 用户计数，映射 t_user_count 表。
// 与 User 一对一，注册时通过 MQ 异步创建。
// 计数更新由 MQ Consumer 异步处理，读时优先查 Redis。
type UserCount struct {
	UserID         int64     `gorm:"column:user_id;primaryKey"               json:"user_id"`
	NoteCount      uint      `gorm:"column:note_count;default:0"             json:"note_count"`      // 发布笔记数
	FollowerCount  uint      `gorm:"column:follower_count;default:0"         json:"follower_count"`  // 粉丝数
	FollowingCount uint      `gorm:"column:following_count;default:0"        json:"following_count"` // 关注数
	LikedCount     uint      `gorm:"column:liked_count;default:0"            json:"liked_count"`     // 获赞总数
	CollectedCount uint      `gorm:"column:collected_count;default:0"        json:"collected_count"` // 被收藏总数
	UpdatedAt      time.Time `gorm:"column:updated_at;autoUpdateTime"        json:"updated_at"`
}

func (UserCount) TableName() string {
	return "t_user_count"
}
