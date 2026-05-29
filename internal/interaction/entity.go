// Package interaction 互动模块：点赞、收藏（含收藏夹）、评论（楼中楼）、转发。
//
// 包含实体：
//   - t_like            点赞表
//   - t_collect_folder  收藏夹表
//   - t_collect         收藏表
//   - t_comment         评论表（楼中楼模式）
//
// 数据访问：
//   - MySQL：互动记录的创建/删除、统一查询
//   - Redis：计数缓存（note:count:{id} Hash）、点赞状态判断（走 DB 唯一索引）
//   - MQ：interaction topic 异步更新计数、发送通知
//
// 设计要点：
//   - 所有互动操作均为幂等（DB 唯一索引兜底）
//   - 取消操作直接删除对应记录 + 发 MQ 递减计数
//   - 评论采用楼中楼模式（parent_id 标记根评论，reply_to 标记回复目标）
//   - 暂不支持评论点赞
package interaction

import (
	"time"
)

// Like 点赞记录，映射 t_like 表。
// 逻辑删除：取消赞时设置 is_deleted=1，不物理删除。
// uk_user_note 唯一索引包含 is_deleted，保证：
//   - 未删除时同一用户对同一笔记只能点赞一次
//   - 逻辑删除后 is_deleted=1，不与新记录冲突，允许重新点赞
type Like struct {
	ID        int64     `gorm:"column:id;primaryKey"                                                   json:"id"`
	UserID    int64     `gorm:"column:user_id;uniqueIndex:uk_user_note;not null"                       json:"user_id"`     // 点赞用户 ID
	NoteID    int64     `gorm:"column:note_id;uniqueIndex:uk_user_note;index:idx_note;not null"        json:"note_id"`     // 被点赞笔记 ID
	IsDeleted int8      `gorm:"column:is_deleted;uniqueIndex:uk_user_note;default:0"                   json:"-"`           // 0正常 1已取消
	CreatedAt time.Time `gorm:"column:created_at;autoCreateTime"                                       json:"created_at"`
	UpdatedAt time.Time `gorm:"column:updated_at;autoUpdateTime"                                       json:"updated_at"`
}

func (Like) TableName() string {
	return "t_like"
}

// CollectFolder 收藏夹，映射 t_collect_folder 表。
// 用户注册时自动创建默认收藏夹（name="默认收藏夹"）。
// 每个用户可创建多个自定义收藏夹。
type CollectFolder struct {
	ID        int64     `gorm:"column:id;primaryKey"                        json:"id"`
	UserID    int64     `gorm:"column:user_id;index:idx_user;not null"      json:"user_id"`   // 所有者 ID
	Name      string    `gorm:"column:name;size:64;default:'默认收藏夹'"        json:"name"`  // 收藏夹名称
	IsPublic  int8      `gorm:"column:is_public;default:1"                  json:"is_public"` // 1公开 0私密
	Count     uint      `gorm:"column:count;default:0"                      json:"count"`     // 收藏夹内笔记数量
	CreatedAt time.Time `gorm:"column:created_at;autoCreateTime"            json:"created_at"`
}

func (CollectFolder) TableName() string {
	return "t_collect_folder"
}

// Collect 收藏记录，映射 t_collect 表。
// uk_user_note 唯一索引保证同一用户对同一笔记只能收藏一次。
// 如需移到不同收藏夹，更新 folder_id 即可。
type Collect struct {
	ID        int64     `gorm:"column:id;primaryKey"                                           json:"id"`
	UserID    int64     `gorm:"column:user_id;uniqueIndex:uk_user_note;not null"               json:"user_id"`   // 收藏用户 ID
	NoteID    int64     `gorm:"column:note_id;uniqueIndex:uk_user_note;not null"               json:"note_id"`   // 被收藏笔记 ID
	FolderID  int64     `gorm:"column:folder_id;index:idx_folder;default:0"                    json:"folder_id"` // 所属收藏夹 ID，0 为默认收藏夹
	CreatedAt time.Time `gorm:"column:created_at;autoCreateTime"                               json:"created_at"`
}

func (Collect) TableName() string {
	return "t_collect"
}

// Comment 评论，映射 t_comment 表（楼中楼模式）。
//
// 楼中楼设计：
//   - 一级评论（直接评论笔记）：parent_id=0, reply_to=0, reply_uid=0
//   - 回复一级评论：parent_id=被回复的根评论ID, reply_to=被回复的评论ID, reply_uid=被回复的用户ID
//   - 回复子评论：与回复一级评论相同（所有回复扁平挂在根评论下）
//
// 删除为软删除（status=2），评论内容物理保留。
// 暂不支持评论点赞功能。
type Comment struct {
	ID        int64     `gorm:"column:id;primaryKey"                                             json:"id"`
	NoteID    int64     `gorm:"column:note_id;index:idx_note_parent;not null"                    json:"note_id"`   // 所属笔记 ID
	UserID    int64     `gorm:"column:user_id;index:idx_user;not null"                           json:"user_id"`   // 评论者 ID
	ParentID  int64     `gorm:"column:parent_id;index:idx_note_parent;default:0"                 json:"parent_id"` // 根评论 ID，0 表示自己就是根
	ReplyTo   int64     `gorm:"column:reply_to;default:0"                                        json:"reply_to"`  // 回复目标评论 ID
	ReplyUID  int64     `gorm:"column:reply_uid;default:0"                                       json:"reply_uid"` // 回复目标用户 ID
	Content   string    `gorm:"column:content;size:1000;not null"                                json:"content"`   // 评论内容（最大 1000 字符）
	Status    int8      `gorm:"column:status;default:1"                                          json:"status"`    // 1正常 2删除
	CreatedAt time.Time `gorm:"column:created_at;autoCreateTime"                                 json:"created_at"`
}

func (Comment) TableName() string {
	return "t_comment"
}
