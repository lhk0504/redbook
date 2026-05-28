// Package mq 消息队列模块：本地消息表 + RocketMQ producer/consumer。
//
// 本地消息表（Transactional Outbox Pattern）：
//   - 业务操作和消息写入在同一个 MySQL 事务中，保证原子性
//   - 后台定时任务扫描 pending 状态的消息，发送到 RocketMQ
//   - 发送成功后标记为 sent，超过最大重试次数标记为 failed
//   - 保证"至少一次投递"，consumer 端需做幂等处理
package mq

import (
	"time"
)

// LocalMessage 本地消息表，映射 t_local_message 表。
//
// 使用流程：
//  1. 业务操作（如发布笔记）时，在同一个事务中 INSERT 本表
//  2. 后台定时任务扫描 status=0 且 next_retry_at <= NOW() 的记录
//  3. 发送到 RocketMQ 对应的 topic
//  4. 发送成功 → status=1, sent_at=NOW()
//  5. 发送失败 → retry_count+1, next_retry_at=NOW()+backoff
//  6. 超过 max_retries → status=2（人工介入）
type LocalMessage struct {
	ID          int64      `gorm:"column:id;primaryKey"                                 json:"id"`
	Topic       string     `gorm:"column:topic;size:64;not null"                        json:"topic"`         // 目标 MQ topic，如 note_publish
	Key         string     `gorm:"column:key;size:128;not null"                         json:"key"`           // 消息 key，用于 MQ 分区有序 + consumer 幂等去重，如 note:{note_id}
	Payload     string     `gorm:"column:payload;type:text;not null"                    json:"payload"`       // 消息体 JSON（note 信息、操作类型等）
	Status      int8       `gorm:"column:status;index:idx_status_retry;default:0"       json:"status"`        // 0待发送 1已发送 2失败（超过重试次数）
	RetryCount  int        `gorm:"column:retry_count;default:0"                         json:"retry_count"`   // 已重试次数
	MaxRetries  int        `gorm:"column:max_retries;default:3"                         json:"max_retries"`   // 最大重试次数，超过后标记为 failed
	NextRetryAt time.Time  `gorm:"column:next_retry_at;index:idx_status_retry;not null" json:"next_retry_at"` // 下次重试时间（指数退避）
	CreatedAt   time.Time  `gorm:"column:created_at;autoCreateTime"                     json:"created_at"`
	UpdatedAt   time.Time  `gorm:"column:updated_at;autoUpdateTime"                     json:"updated_at"`
	SentAt      *time.Time `gorm:"column:sent_at"                                       json:"sent_at"`       // 发送成功时间（nil 表示未发送）
}

func (LocalMessage) TableName() string {
	return "t_local_message"
}

const (
	MsgStatusPending = 0 // 待发送
	MsgStatusSent    = 1 // 已发送
	MsgStatusFailed  = 2 // 失败（超过最大重试次数）
)
