package comment

import "strconv"

// CreateCommentRequest 发表评论请求。
// NoteID 接受字符串形式的 ID（前端传入），在 handler 中转为 int64。
type CreateCommentRequest struct {
	NoteID  string `json:"note_id"  binding:"required"`
	Content string `json:"content"  binding:"required,max=1000"`
}

// GetNoteID 将字符串 note_id 转为 int64。
func (r *CreateCommentRequest) GetNoteID() (int64, error) {
	return strconv.ParseInt(r.NoteID, 10, 64)
}

type ReplyCommentRequest struct {
	Content string `json:"content" binding:"required,max=1000"`
}

type CommentResponse struct {
	ID        string `json:"id"`
	NoteID    int64  `json:"note_id"`
	UserID    int64  `json:"user_id"`
	ParentID  int64  `json:"parent_id"`
	ReplyTo   int64  `json:"reply_to"`
	ReplyUID  int64  `json:"reply_uid"`
	Content   string `json:"content"`
	LikeCount int64  `json:"like_count"`
	CreatedAt string `json:"created_at"`
}
