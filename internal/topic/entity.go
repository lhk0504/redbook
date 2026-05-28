// Package topic 话题模块：话题管理、话题聚合 Feed。
//
// 包含实体：
//   - t_topic       话题表
//   - t_note_topic  笔记-话题关联表
//
// 数据访问：
//   - MySQL：话题 CRUD、关联关系查询
//   - MQ：note_publish topic 异步更新话题的 note_count
//   - Meilisearch：话题搜索
//
// 设计要点：
//   - 发布笔记时如果携带话题名，系统自动查找或创建对应话题
//   - 话题的 note_count 由 MQ Consumer 异步维护（最终一致性）
//   - 话题列表按 note_count 降序排列
package topic

import (
	"time"
)

// Topic 话题，映射 t_topic 表。
// name 为唯一标识，发布笔记时可以 #话题名 的方式引用。
type Topic struct {
	ID        int64     `gorm:"column:id;primaryKey"               json:"id"`
	Name      string    `gorm:"column:name;uniqueIndex;size:64"    json:"name"`       // 话题名（唯一）
	Cover     string    `gorm:"column:cover;size:512;default:''"   json:"cover"`      // 话题封面图
	NoteCount uint      `gorm:"column:note_count;default:0"        json:"note_count"` // 关联笔记数（MQ 异步更新）
	Status    int8      `gorm:"column:status;default:1"            json:"status"`     // 1正常 2隐藏
	CreatedAt time.Time `gorm:"column:created_at;autoCreateTime"   json:"created_at"`
}

func (Topic) TableName() string {
	return "t_topic"
}

// NoteTopic 笔记-话题关联表，映射 t_note_topic 表。
// 多对多关联：一个笔记可以关联多个话题，一个话题下可以有多个笔记。
type NoteTopic struct {
	ID      int64 `gorm:"column:id;primaryKey"                                       json:"id"`
	NoteID  int64 `gorm:"column:note_id;uniqueIndex:uk_note_topic;not null"          json:"note_id"`  // 笔记 ID
	TopicID int64 `gorm:"column:topic_id;uniqueIndex:uk_note_topic;index:idx_topic"  json:"topic_id"` // 话题 ID
}

func (NoteTopic) TableName() string {
	return "t_note_topic"
}
