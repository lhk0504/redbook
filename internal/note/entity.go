// Package note 笔记模块：发布、编辑、删除笔记，图片管理，草稿。
//
// 包含实体：
//   - t_note        笔记主表（图片和标签均以 JSON 数组内嵌）
//   - t_note_count  笔记计数（独立成表避免 UPDATE 热点行锁）
//
// 数据访问：
//   - MySQL：笔记 CURD、计数持久化
//   - Redis：笔记缓存（note:{id} Hash）、计数缓存（note:count:{id} Hash）
//   - Meilisearch：笔记全文检索索引
//   - MinIO：图片对象存储
package note

import (
	"database/sql/driver"
	"encoding/json"
	"fmt"
	"time"
)

// JSONStrings 通用 JSON 字符串数组类型，用于存储 images、tags 等。
// 实现 driver.Valuer 和 sql.Scanner 以支持 MySQL JSON 字段自动读写。
type JSONStrings []string

// Value 写入 MySQL 时序列化为 JSON。
func (s JSONStrings) Value() (driver.Value, error) {
	if s == nil {
		return "[]", nil
	}
	return json.Marshal(s)
}

// Scan 从 MySQL 读取时反序列化 JSON。
func (s *JSONStrings) Scan(src interface{}) error {
	if src == nil {
		*s = JSONStrings{}
		return nil
	}
	var data []byte
	switch v := src.(type) {
	case []byte:
		data = v
	case string:
		data = []byte(v)
	default:
		return fmt.Errorf("unsupported type for JSONStrings: %T", src)
	}
	return json.Unmarshal(data, s)
}

// Note 笔记主表，映射 t_note 表。
// status 控制笔记生命周期：0草稿 → 1审核中 → 2已发布 / 3违规。
// GORM 软删除：笔记删除后仍保留物理记录但不可见。
type Note struct {
	ID         int64       `gorm:"column:id;primaryKey"                        json:"id"`
	UserID     int64       `gorm:"column:user_id;not null"                     json:"user_id"`    // 作者 ID
	Title      string      `gorm:"column:title;size:128;default:''"            json:"title"`      // 标题
	Content    string      `gorm:"column:content;type:text"                    json:"content"`    // 正文
	Images     JSONStrings `gorm:"column:images;type:json"                     json:"images"`     // 图片列表（JSON 数组，最多 9 张）
	Tags       JSONStrings `gorm:"column:tags;type:json"                       json:"tags"`       // 标签列表（JSON 字符串数组，如 ["穿搭","美食"]）
	Type       int8        `gorm:"column:type;default:1"                       json:"type"`       // 1图文 2视频
	Status     int8        `gorm:"column:status;default:0"                     json:"status"`     // 0草稿 1审核中 2已发布 3违规
	Visibility int8        `gorm:"column:visibility;default:1"                 json:"visibility"` // 1公开 2仅自己
	Longitude  *float64    `gorm:"column:longitude;type:decimal(10,7)"         json:"longitude"`  // 经度
	Latitude   *float64    `gorm:"column:latitude;type:decimal(10,7)"          json:"latitude"`   // 纬度
	City       string      `gorm:"column:city;size:64;default:''"              json:"city"`       // 所在城市
	CreatedAt  time.Time   `gorm:"column:created_at;autoCreateTime"            json:"created_at"`
	UpdatedAt  time.Time   `gorm:"column:updated_at;autoUpdateTime"            json:"updated_at"`
	DeletedAt  *time.Time  `gorm:"column:deleted_at;index"                     json:"-"`          // GORM 软删除
}

func (Note) TableName() string {
	return "t_note"
}

// NoteCount 笔记计数，映射 t_note_count 表。
// 计数主数据源是 Redis（note:count:{note_id} Hash），MySQL 作为持久备份。
// 每分钟定时从 t_count_log 批量合并到本表。
type NoteCount struct {
	NoteID       int64     `gorm:"column:note_id;primaryKey"         json:"note_id"`
	LikeCount    uint      `gorm:"column:like_count;default:0"       json:"like_count"`    // 点赞数
	CollectCount uint      `gorm:"column:collect_count;default:0"    json:"collect_count"` // 收藏数
	CommentCount uint      `gorm:"column:comment_count;default:0"    json:"comment_count"` // 评论数
	ShareCount   uint      `gorm:"column:share_count;default:0"      json:"share_count"`   // 转发数
	ViewCount    uint64    `gorm:"column:view_count;default:0"       json:"view_count"`    // 浏览数
	UpdatedAt    time.Time `gorm:"column:updated_at;autoUpdateTime"  json:"updated_at"`
}

func (NoteCount) TableName() string {
	return "t_note_count"
}
