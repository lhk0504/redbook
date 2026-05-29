// Package mq 后台轮询 worker，扫描本地消息表并发送到 MQ。
package mq

import (
	"context"
	"log"
	"time"

	"redbook/internal/mq/producer"

	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// silentDB 返回一个关闭 SQL 日志的 GORM 实例，避免轮询时每秒刷一条 SQL 日志。
// 仅影响本实例的查询，不影响原始 db 的其他调用方。
func silentDB(db *gorm.DB) *gorm.DB {
	return db.Session(&gorm.Session{
		Logger: logger.Default.LogMode(logger.Silent),
	})
}

// StartWorker 启动后台轮询 goroutine，每秒扫描一次本地消息表。
//
// 使用方式（在 main.go 中）：
//
//	ctx, cancel := context.WithCancel(context.Background())
//	defer cancel()
//	go mq.StartWorker(ctx, db, prod)
//
// 当 ctx 被 cancel 时（服务关闭），worker 退出。
func StartWorker(ctx context.Context, db *gorm.DB, prod producer.Producer) {
	log.Println("[MQ-Worker] started")
	ticker := time.NewTicker(1 * time.Second)
	defer ticker.Stop()

	sdb := silentDB(db) // 轮询查询关闭 SQL 日志

	for {
		select {
		case <-ctx.Done():
			log.Println("[MQ-Worker] stopped")
			return
		case <-ticker.C:
			poll(ctx, sdb, prod)
		}
	}
}

// poll 执行一次轮询：取一批 pending 消息，逐条发送。
func poll(ctx context.Context, db *gorm.DB, prod producer.Producer) {
	var messages []LocalMessage

	// 1. 查询待发送消息：status=0 且 next_retry_at <= NOW()
	if err := db.WithContext(ctx).
		Where("status = ? AND next_retry_at <= ?", MsgStatusPending, time.Now()).
		Order("id").
		Limit(100).
		Find(&messages).Error; err != nil {
		log.Printf("[MQ-Worker] poll error: %v", err)
		return
	}

	if len(messages) == 0 {
		return
	}

	log.Printf("[MQ-Worker] found %d pending messages", len(messages))

	// 2. 逐条发送
	for _, msg := range messages {
		sendMessage(ctx, db, prod, &msg)
	}
}

// sendMessage 发送单条消息，成功则标记 sent，失败则重试或标记 failed。
func sendMessage(ctx context.Context, db *gorm.DB, prod producer.Producer, msg *LocalMessage) {
	err := prod.Send(ctx, msg.Topic, msg.Key, msg.Payload)

	if err == nil {
		// 发送成功
		now := time.Now()
		if err := db.Model(msg).Updates(map[string]interface{}{
			"status":  MsgStatusSent,
			"sent_at": now,
		}).Error; err != nil {
			log.Printf("[MQ-Worker] mark sent error: id=%d err=%v", msg.ID, err)
		}
		return
	}

	// 发送失败
	log.Printf("[MQ-Worker] send failed: id=%d key=%s err=%v", msg.ID, msg.Key, err)

	retryCount := msg.RetryCount + 1
	if retryCount >= msg.MaxRetries {
		// 超过最大重试次数，标记失败
		if err := db.Model(msg).Updates(map[string]interface{}{
			"status":      MsgStatusFailed,
			"retry_count": retryCount,
		}).Error; err != nil {
			log.Printf("[MQ-Worker] mark failed error: id=%d err=%v", msg.ID, err)
		}
		log.Printf("[MQ-Worker] message failed after %d retries: id=%d", retryCount, msg.ID)
	} else {
		// 指数退避：1s → 2s → 4s
		backoff := time.Duration(1<<retryCount) * time.Second
		if err := db.Model(msg).Updates(map[string]interface{}{
			"retry_count":   retryCount,
			"next_retry_at": time.Now().Add(backoff),
		}).Error; err != nil {
			log.Printf("[MQ-Worker] update retry error: id=%d err=%v", msg.ID, err)
		}
	}
}
