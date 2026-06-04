// Package notification 通知模块：消息推送、未读计数、SSE 实时推送。
//
// 包含实体：
//   - t_notification  通知表（简化版，未读逻辑由 Redis 计数器管理）
//
// 数据访问：
//   - MySQL：通知持久化存储，分页查询
//   - Redis：user:unread:{uid} Hash 缓存各类型未读计数
//   - MQ：notification consumer 监听各业务事件，异步写入通知
//   - SSE：服务端主动推送新通知给在线用户
//
// 通知类型：
//   type=1 点赞
//   type=2 评论
//   type=3 关注
//   type=5 系统
//
// 未读逻辑：
//   - 不对每条通知标记 is_read，只维护 Redis 计数器
//   - 用户在线 → SSE 推送 + 写 DB + 计数 +1
//   - 用户离线 → 只写 DB + 计数 +1
//   - 用户点进通知页 → 返回列表 + 未读数
//   - 用户点"全部已读" → 计数归零
package notification

import (
	"time"
)

// Notification 通知记录，映射 t_notification 表。
type Notification struct {
	ID        int64     `gorm:"column:id;primaryKey"          json:"id"`
	UserID    int64     `gorm:"column:user_id;not null"       json:"user_id"`    // 接收者 ID
	SenderID  int64     `gorm:"column:sender_id;default:0"    json:"sender_id"`  // 触发者 ID，0=系统
	Type      int8      `gorm:"column:type;not null"          json:"type"`       // 1点赞 2评论 3关注
	TargetID  int64     `gorm:"column:target_id;default:0"    json:"target_id"`  // 目标 ID
	Content   string    `gorm:"column:content;size:255"       json:"content"`    // 摘要
	CreatedAt time.Time `gorm:"column:created_at;autoCreateTime" json:"created_at"`
}

func (Notification) TableName() string {
	return "t_notification"
}
