package note

// CreateNoteRequest 发布笔记 / 保存草稿共用的请求体。
// 三个接口共用此结构：
//
//	POST /api/note        → status=2（已发布）
//	POST /api/note/draft  → status=0（草稿）
//	PUT /api/note/:id/publish → 草稿转发布（status 0→2）
type CreateNoteRequest struct {
	Title     string   `json:"title"`                                    // 标题，可选，最长 128 字符
	Content   string   `json:"content"   binding:"required"`             // 正文，必填
	Images    []string `json:"images"    binding:"max=9,dive,required"`  // MinIO object key 列表，最多 9 张，每张不能为空
	Tags      []string `json:"tags"`                                     // 自定义标签，如 ["穿搭","美食"]
	TopicIDs  []int64  `json:"topic_ids"`                                // 已有话题 ID 列表（引用已有，不自动创建）
	City      string   `json:"city"`                                     // 同城定位城市
	Longitude *float64 `json:"longitude"`                                // 经度（可选，指针区分未传和 0）
	Latitude  *float64 `json:"latitude"`                                 // 纬度（可选，指针区分未传和 0）
}

// NoteResponse 发布笔记成功后返回笔记 ID。
type NoteResponse struct {
	NoteID int64 `json:"note_id"` // 新创建的笔记 Snowflake ID
}
