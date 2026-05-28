// Package feed Feed 流模块：关注页时间线、发现页、同城 Feed、话题聚合、浏览历史。
//
// 本模块不直接拥有数据库表，主要操作 Redis 数据结构和聚合查询其他模块数据。
//
// 包含实体：
//   - t_count_log  计数变更日志表（用于 Redis 计数恢复，由 interaction MQ consumer 写入）
//
// 数据访问：
//   - Redis：
//     feed:following:{uid} ZSet  — 关注 Feed 时间线（小 V 推送模式）
//     feed:author:{uid} ZSet     — 作者笔记列表（大 V 读时拉取模式）
//     hot:rank ZSet              — 全局热度排行
//     history:{uid} ZSet         — 用户浏览历史
//     note:view:{note_id} HyperLogLog — 去重浏览量
//   - MySQL：分页查询笔记 / 用户详情补全
//   - Meilisearch：同城 Feed 按城市筛选
//
// Feed 推拉结合策略：
//   - 粉丝 < 1000（小 V）：发布时推送到每个粉丝的 feed:following ZSet
//   - 粉丝 >= 1000（大 V）：不推，读时从 feed:author:{author_uid} 拉取
//   - 用户刷 Feed 时合并两路数据，按时间戳排序，游标分页返回
package feed

import (
	"time"
)

// CountLog 计数变更日志，映射 t_count_log 表。
//
// 用途：
//   - 由 Count Log Consumer 在每次互动操作时写入（每条记录记录单次变更的 +1 或 -1）
//   - 定时任务每分钟扫描 status=0 的未同步记录，批量合并到 t_note_count
//   - 完成同步后标记为 status=1
//   - Redis 计数丢失时，可从本表重放未同步日志来恢复数据
//
// 示例记录：note_id=12345, field="like_count", delta=+1, status=0
type CountLog struct {
	ID        int64     `gorm:"column:id;primaryKey"                              json:"id"`
	NoteID    int64     `gorm:"column:note_id;index:idx_note;not null"            json:"note_id"`    // 笔记 ID
	Field     string    `gorm:"column:field;size:32;not null"                     json:"field"`      // 变更字段名 like_count / collect_count / comment_count / share_count / view_count
	Delta     int       `gorm:"column:delta;not null"                             json:"delta"`      // 变化量（+1 或 -1）
	Status    int8      `gorm:"column:status;index:idx_status_created;default:0"  json:"status"`     // 0未同步 1已同步
	CreatedAt time.Time `gorm:"column:created_at;index:idx_status_created;autoCreateTime" json:"created_at"`
}

func (CountLog) TableName() string {
	return "t_count_log"
}
