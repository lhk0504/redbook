package note

import "time"

// CreateNoteRequest 发布笔记 / 保存草稿共用的请求体。
// 三个接口共用此结构：
//
//	POST /api/note        → status=1（审核中）
//	POST /api/note/draft  → status=0（草稿）
//	PUT /api/note/:id/publish → 草稿转发布（status 0→1）
type CreateNoteRequest struct {
	Title     string   `json:"title"`                                    // 标题，可选，最长 128 字符
	Content   string   `json:"content"   binding:"required"`             // 正文，必填
	Images    []string `json:"images"    binding:"max=9,dive,required"`  // MinIO object key 列表，最多 9 张，每张不能为空
	Tags      []string `json:"tags"`                                     // 自定义标签，如 ["穿搭","美食"]
	TopicIDs  []int64  `json:"topic_ids"`                                // 已有话题 ID 列表（引用已有，不自动创建）
	City      string   `json:"city"`                                     // 同城定位城市
	Longitude *float64 `json:"longitude"`                                // 经度（可选，指针区分未传和 0）
	Latitude  *float64 `json:"latitude"`                                 // 纬度（可选，指针区分未传和 0)
}

// NoteResponse 发布笔记成功后返回笔记 ID。
type NoteResponse struct {
	NoteID int64 `json:"note_id"` // 新创建的笔记 Snowflake ID
}

// NoteDetailResponse 笔记详情响应。
// 包含笔记基础信息 + 作者信息 + 互动计数。
type NoteDetailResponse struct {
	// 笔记基础信息
	ID         int64     `json:"id"`          // 笔记 ID
	UserID     int64     `json:"user_id"`     // 作者 ID
	Title      string    `json:"title"`       // 标题
	Content    string    `json:"content"`     // 正文
	Images     []string  `json:"images"`      // 图片列表
	Tags       []string  `json:"tags"`        // 标签列表
	Type       int8      `json:"type"`        // 1图文 2视频
	City       string    `json:"city"`        // 所在城市
	CreatedAt  time.Time `json:"created_at"`  // 发布时间

	// 作者信息
	AuthorUID      string `json:"author_uid"`       // 作者小红书号
	AuthorNickname string `json:"author_nickname"`   // 作者昵称
	AuthorAvatar   string `json:"author_avatar"`     // 作者头像

	// 互动计数
	LikeCount    uint `json:"like_count"`    // 点赞数
	CollectCount uint `json:"collect_count"` // 收藏数
	CommentCount uint `json:"comment_count"` // 评论数
	ViewCount    uint `json:"view_count"`    // 浏览数
}
