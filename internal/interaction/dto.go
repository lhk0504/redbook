package interaction

// LikeRequest 点赞/取消点赞请求。
type LikeRequest struct {
	NoteID int64 `json:"note_id" binding:"required"` // 笔记 ID
	Action int8  `json:"action"  binding:"required,oneof=1 2"` // 1点赞 2取消点赞
}

// LikeResponse 点赞/取消点赞响应。
type LikeResponse struct {
	NoteID    int64 `json:"note_id"`
	Action    int8  `json:"action"`     // 1点赞 2取消
	LikeCount int64 `json:"like_count"` // 操作后最新点赞数
}

// LikedResponse 查询是否已点赞。
type LikedResponse struct {
	NoteID int64 `json:"note_id"`
	Liked  bool  `json:"liked"`
}
