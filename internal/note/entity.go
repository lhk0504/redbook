// Package note 笔记模块：发布、编辑、删除笔记，图片管理，草稿。
//
// 包含实体：
//   - t_note        笔记主表
//   - t_note_image  笔记图片
//   - t_note_count  笔记计数（独立成表避免 UPDATE 热点行锁）
//   - t_tag         标签表
//   - t_note_tag    笔记-标签关联表
//
// 数据访问：
//   - MySQL：笔记 CURD、图片记录、计数持久化
//   - Redis：笔记缓存（note:{id} Hash）、计数缓存（note:count:{id} Hash）
//   - Meilisearch：笔记全文检索索引
//   - MinIO：图片对象存储
package note

import (
	"time"
)

// Note 笔记主表，映射 t_note 表。
// status 控制笔记生命周期：0草稿 → 1审核中 → 2已发布 / 3违规。
// GORM 软删除：笔记删除后仍保留物理记录但不可见。
type Note struct {
	ID         int64      `gorm:"column:id;primaryKey"                        json:"id"`
	UserID     int64      `gorm:"column:user_id;not null"                     json:"user_id"`    // 作者 ID
	Title      string     `gorm:"column:title;size:128;default:''"            json:"title"`      // 标题
	Content    string     `gorm:"column:content;type:text"                    json:"content"`    // 正文
	Type       int8       `gorm:"column:type;default:1"                       json:"type"`       // 1图文 2视频
	Status     int8       `gorm:"column:status;default:0"                     json:"status"`     // 0草稿 1审核中 2已发布 3违规
	Visibility int8       `gorm:"column:visibility;default:1"                 json:"visibility"` // 1公开 2仅自己
	Longitude  *float64   `gorm:"column:longitude;type:decimal(10,7)"         json:"longitude"`  // 经度
	Latitude   *float64   `gorm:"column:latitude;type:decimal(10,7)"          json:"latitude"`   // 纬度
	City       string     `gorm:"column:city;size:64;default:''"              json:"city"`       // 所在城市
	CreatedAt  time.Time  `gorm:"column:created_at;autoCreateTime"            json:"created_at"`
	UpdatedAt  time.Time  `gorm:"column:updated_at;autoUpdateTime"            json:"updated_at"`
	DeletedAt  *time.Time `gorm:"column:deleted_at;index"                     json:"-"`          // GORM 软删除
}

func (Note) TableName() string {
	return "t_note"
}

// NoteImage 笔记图片，映射 t_note_image 表。
// object_key 存储 MinIO 的 object key，前端拼接 MinIO endpoint 获取实际图片 URL。
type NoteImage struct {
	ID        int64  `gorm:"column:id;primaryKey"       json:"id"`
	NoteID    int64  `gorm:"column:note_id;not null"    json:"note_id"`    // 所属笔记 ID
	ObjectKey string `gorm:"column:object_key;size:512" json:"object_key"` // MinIO object key，非完整 URL
	Width     uint   `gorm:"column:width;default:0"     json:"width"`      // 图片宽度
	Height    uint   `gorm:"column:height;default:0"    json:"height"`     // 图片高度
	Sort      uint16 `gorm:"column:sort;default:0"      json:"sort"`       // 排列序号，越小越靠前
}

func (NoteImage) TableName() string {
	return "t_note_image"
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

// Tag 标签表，映射 t_tag 表。
// 笔记发布时携带标签文本，系统自动查找或创建对应 Tag 记录。
type Tag struct {
	ID        int64     `gorm:"column:id;primaryKey"                  json:"id"`
	Name      string    `gorm:"column:name;uniqueIndex;size:32"       json:"name"`       // 标签名（唯一）
	NoteCount uint      `gorm:"column:note_count;default:0"           json:"note_count"` // 关联笔记数
	CreatedAt time.Time `gorm:"column:created_at;autoCreateTime"      json:"created_at"`
}

func (Tag) TableName() string {
	return "t_tag"
}

// NoteTag 笔记-标签关联表，映射 t_note_tag 表。
// 多对多关联：一个笔记可以有多个标签，一个标签可以关联多个笔记。
type NoteTag struct {
	ID     int64 `gorm:"column:id;primaryKey"                            json:"id"`
	NoteID int64 `gorm:"column:note_id;uniqueIndex:uk_note_tag"          json:"note_id"`
	TagID  int64 `gorm:"column:tag_id;uniqueIndex:uk_note_tag;index"     json:"tag_id"`
}

func (NoteTag) TableName() string {
	return "t_note_tag"
}
