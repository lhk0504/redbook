package interaction

import (
	"encoding/json"
	"fmt"
	"time"
)

// LikeRequest 点赞/取消点赞请求。
// NoteID 接受 string 或 int64，兼容 BigIntAsString 中间件将 ID 转为字符串的场景。
type LikeRequest struct {
	NoteID int64 `json:"note_id" binding:"required" swaggertype:"string"` // 笔记 ID
	Action int8  `json:"action"  binding:"required,oneof=1 2"`            // 1点赞 2取消点赞
}

// UnmarshalJSON 自定义反序列化，兼容 note_id 为 string 或 int64。
func (r *LikeRequest) UnmarshalJSON(data []byte) error {
	var raw struct {
		NoteID json.Number `json:"note_id"`
		Action int8        `json:"action"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	id, err := raw.NoteID.Int64()
	if err != nil {
		return fmt.Errorf("invalid note_id: %v", err)
	}
	r.NoteID = id
	r.Action = raw.Action
	return nil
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

// LikedNoteItem 点赞列表项。
type LikedNoteItem struct {
	NoteID    int64     `json:"note_id"`
	Title     string    `json:"title"`
	Content   string    `json:"content"`
	Images    []string  `json:"images"`
	City      string    `json:"city"`
	CreatedAt time.Time `json:"created_at"`
}
