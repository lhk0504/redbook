// Package notification 通知模块：消息推送、未读计数、WebSocket 实时推送。
//
// 包含实体：
//   - t_notification  通知表
//
// 数据访问：
//   - MySQL：通知持久化存储，分页查询
//   - Redis：user:unread:{uid} Hash 缓存各类型未读计数
//   - MQ：notification topic 监听各业务事件，异步写入通知 + WebSocket 推送
//   - WebSocket：服务端主动推送新通知给在线用户
//
// 通知类型：
//   type=1 点赞  — target_type=1笔记
//   type=2 收藏  — target_type=1笔记
//   type=3 评论  — target_type=1笔记（一级评论） / target_type=2评论（楼中楼回复）
//   type=4 关注  — target_type=0（无目标实体）
//   type=5 系统  — target_type=0（管理员推送）
package notification

import (
	"time"
)

// Notification 通知记录，映射 t_notification 表。
// 由 notification MQ Consumer 异步写入，非业务请求同步写入（避免耦合）。
type Notification struct {
	ID         int64     `gorm:"column:id;primaryKey"                                                json:"id"`
	UserID     int64     `gorm:"column:user_id;index:idx_user_read;not null"                         json:"user_id"`     // 接收者 ID（谁收到通知）
	SenderID   int64     `gorm:"column:sender_id;default:0"                                          json:"sender_id"`   // 触发者 ID（谁触发的通知），0 表示系统通知
	Type       int8      `gorm:"column:type;not null"                                                json:"type"`        // 1点赞 2收藏 3评论 4关注 5系统
	TargetType int8      `gorm:"column:target_type;default:0"                                        json:"target_type"` // 目标实体类型：1笔记 2评论
	TargetID   int64     `gorm:"column:target_id;default:0"                                          json:"target_id"`   // 目标实体 ID
	Content    string    `gorm:"column:content;size:255;default:''"                                   json:"content"`     // 通知摘要文本（如 "用户A 赞了你的笔记"）
	IsRead     int8      `gorm:"column:is_read;index:idx_user_read;default:0"                         json:"is_read"`     // 0未读 1已读
	CreatedAt  time.Time `gorm:"column:created_at;index:idx_user_read;autoCreateTime"                json:"created_at"`
	UpdatedAt  time.Time `gorm:"column:updated_at;autoUpdateTime"                                    json:"updated_at"`  // 记录已读标记时间
}

func (Notification) TableName() string {
	return "t_notification"
}
