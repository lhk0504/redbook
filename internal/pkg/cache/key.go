// Package cache 集中管理所有 Redis 缓存 key 和 TTL。
//
// 所有 Redis key 的生成函数都在此包中定义，业务层通过函数调用获取 key，
// 避免 key 散落在各文件中导致的维护困难。
//
// Key 命名规范：{module}:{entity}:{id}
//
//	access:{uid}:{jti}     — access token 白名单
//	refresh:{uid}:{jti}    — refresh token 白名单
//	note:{note_id}           — 笔记详情缓存（不含作者信息）
//	user:{uid}              — 用户信息缓存
package cache

import (
	"fmt"
	"strconv"
	"time"
)

// ============================================================
// TTL 常量（所有缓存过期时间统一管理）
// ============================================================

const (
	NoteTTL       = 12 * time.Hour     // 笔记缓存基础 TTL（实际 = NoteTTL + 随机 0~NoteTTLJitter）
	NoteTTLJitter = 30 * time.Minute   // 笔记缓存随机抖动上限，防止缓存雪崩
	UserTTL       = 24 * time.Hour     // 用户信息缓存 TTL
	AccessTTL     = 30 * time.Minute   // access token TTL（需与 config 中 jwt.access_expire 一致）
	RefreshTTL    = 7 * 24 * time.Hour // refresh token TTL（需与 config 中 jwt.refresh_expire 一致）
)

// ============================================================
// Token 相关 key
// ============================================================

// AccessKey access token 白名单 key。
// 格式：access:{uid}:{jti}
// TTL：与 token 有效期一致，过期自动删除。
func AccessKey(uid, jti string) string {
	return fmt.Sprintf("access:%s:%s", uid, jti)
}

// RefreshKey refresh token 白名单 key。
// 格式：refresh:{uid}:{jti}
// TTL：与 refresh token 有效期一致。
func RefreshKey(uid, jti string) string {
	return fmt.Sprintf("refresh:%s:%s", uid, jti)
}

// ============================================================
// 笔记相关 key
// ============================================================

// NoteKey 笔记详情缓存 key。
// 格式：note:{note_id}
// TTL：NoteTTL + 随机 NoteTTLJitter
func NoteKey(noteID int64) string {
	return fmt.Sprintf("note:%d", noteID)
}
func NoteLikeUserSZSet(noteId int64) string {
	return fmt.Sprintf("note:liked:%d", noteId)
}

// UserNotesKey 用户笔记索引 ZSet key。
// 格式：user:notes:{user_id}
// score = 审核通过时间戳（UnixNano），member = note_id
// 用于用户主页 "我的笔记" 列表查询。
func UserNotesKey(userID int64) string {
	return fmt.Sprintf("user:notes:%d", userID)
}

// FeedDiscoverMaxLen 发现页 Feed ZSet 最大长度。
const FeedDiscoverMaxLen = 1000

// FeedDiscoverKey 发现页 Feed ZSet key。
// 格式：feed:discover
// score = 发布时间戳，member = note_id
// 裁剪至最新 FeedDiscoverMaxLen 条。
func FeedDiscoverKey() string {
	return "feed:discover"
}

// FeedFollowingKey 用户关注流 ZSet key。
// 格式：feed:following:{user_id}
// 存储小 V 推送的笔记，score = 发布时间戳（UnixMicro），member = note_id。
func FeedFollowingKey(userID int64) string {
	return fmt.Sprintf("feed:following:%d", userID)
}

// FeedAuthorKey 作者笔记 ZSet key（大 V 专用）。
// 格式：feed:author:{user_id}
// 存储大 V 发布的笔记，读时拉取。
func FeedAuthorKey(userID int64) string {
	return fmt.Sprintf("feed:author:%d", userID)
}

// ============================================================
// 用户相关 key
// ============================================================

// UserKey 用户信息缓存 key。
// 格式：user:{user_id}
// TTL：UserTTL
func UserKey(userID int64) string {
	return fmt.Sprintf("user:profile:%d", userID)
}

// UserCounterKey 用户 ID 自增计数器 key。
// 使用 Redis INCR 生成分布式唯一用户 ID。
func UserCounterKey() string {
	return "user:id:counter"
}
func UserLikeNoteZSet(userId int64) string {
	return fmt.Sprintf("user:liked:%d", userId)
}

// UserCountKey 用户计数缓存 key。
// 格式：user:count:{user_id}
// 存储：note_count, follower_count, following_count, liked_count, collected_count
func UserCountKey(userID int64) string {
	return fmt.Sprintf("user:count:%d", userID)
}

// UserFollowingKey 用户关注列表 ZSet key。
// 格式：user:following:{user_id}
// score = 关注时间戳，member = 被关注者 ID
// 永不过期。
func UserFollowingKey(userID int64) string {
	return fmt.Sprintf("user:following:%d", userID)
}

// UserFollowersKey 用户粉丝列表 ZSet key。
// 格式：user:followers:{user_id}
// score = 关注时间戳，member = 粉丝 ID
// 永不过期。
func UserFollowersKey(userID int64) string {
	return fmt.Sprintf("user:followers:%d", userID)
}

// UserBlockingKey 用户黑名单 ZSet key。
// 格式：user:blocking:{user_id}
// score = 拉黑时间戳，member = 被拉黑者 ID
// 永不过期。
func UserBlockingKey(userID int64) string {
	return fmt.Sprintf("user:blocking:%d", userID)
}

// UserUnreadKey 用户未读通知计数 Hash key。
// 格式：user:unread:{user_id}
// 字段：like, follow, comment
func UserUnreadKey(userID int64) string {
	return fmt.Sprintf("user:unread:%d", userID)
}

// UserActiveKey 用户每日活跃 Bitmap key。
// 格式：user:active:{yyyyMMdd}
// 每天一个 Bitmap，第 N 位 = 1 表示用户 N 当天活跃。
// TTL：7 天，过期自动清理。
func UserActiveKey(date string) string {
	return fmt.Sprintf("user:active:%s", date)
}

// UserActiveTTL 活跃 Bitmap 保留天数。
const UserActiveTTL = 7 * 24 * time.Hour

// 获取维护当前分钟的桶

func HotMinuteKey(minute string) string {
	return fmt.Sprintf("hot:minute:%s", minute)
}

// 获取当前分钟已经合并的热度排行榜，避免在同一分钟内多次合并

func HotKey(minute string) string {
	return fmt.Sprintf("hot:merge:%s", minute)
}

func FeedTimePushUserInbox(user int64) string {
	return fmt.Sprintf("feed:timepush:user:inbox:%s", strconv.Itoa(int(user)))
}

func NoDuplicateKey(key string) string {
	return fmt.Sprintf("NoDuplicate:%s", key)
}

// NoteCommentsKey 笔记一级评论缓存 ZSet key。
// 格式：note:comments:{note_id}
// score = 评论时间戳，member = 评论 ID
// 缓存最近 100 条一级评论。
const NoteCommentsMaxLen = 100

func NoteCommentsKey(noteID int64) string {
	return fmt.Sprintf("note:comments:%d", noteID)
}

// VActiveFollowersKey 大 V 活跃粉丝 ZSet key。
// 格式：v:active_followers:{user_id}
// 存储活跃粉丝的 user_id，由后台定时任务每 5 分钟刷新。
func VActiveFollowersKey(userID int64) string {
	return fmt.Sprintf("v:active_followers:%d", userID)
}

// LargeVThreshold 大 V 粉丝阈值。
const LargeVThreshold = 10000
