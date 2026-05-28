// Package audit 审核模块：敏感词过滤、用户举报。
//
// 包含实体：
//   - t_report  举报表
//
// 数据访问：
//   - MySQL：举报记录 CURD、管理员审核操作
//   - 敏感词过滤：Aho-Corasick 算法在笔记发布/评论发表时自动触发
//
// 设计要点：
//   - 笔记发布和评论发表时自动调用敏感词过滤器
//   - 命中敏感词的笔记状态设为 1审核中，待人工审核
//   - 图片审核预留对外接口（当前版本不实现，仅 stub）
package audit

import (
	"time"
)

// Report 举报记录，映射 t_report 表。
// 用户可举报笔记、评论或其他用户。
type Report struct {
	ID          int64     `gorm:"column:id;primaryKey"                                    json:"id"`
	UserID      int64     `gorm:"column:user_id;not null"                                 json:"user_id"`     // 举报人 ID
	TargetType  int8      `gorm:"column:target_type;index:idx_target;not null"            json:"target_type"` // 举报目标类型：1笔记 2评论 3用户
	TargetID    int64     `gorm:"column:target_id;index:idx_target;not null"              json:"target_id"`   // 被举报目标 ID
	Reason      int8      `gorm:"column:reason;not null"                                  json:"reason"`      // 举报原因：1垃圾广告 2色情 3违法 4其他
	Description string    `gorm:"column:description;size:500;default:''"                  json:"description"` // 举报详细描述
	Status      int8      `gorm:"column:status;index:idx_status;default:0"               json:"status"`      // 处理状态：0待处理 1已处理 2已驳回
	CreatedAt   time.Time `gorm:"column:created_at;index:idx_status;autoCreateTime"       json:"created_at"`
}

func (Report) TableName() string {
	return "t_report"
}
