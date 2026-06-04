package notification

type NotificationResponse struct {
	ID        int64  `json:"id"`
	SenderID  int64  `json:"sender_id"`
	Type      int8   `json:"type"` // 1点赞 2评论 3关注
	TargetID  int64  `json:"target_id"`
	Content   string `json:"content"`
	CreatedAt string `json:"created_at"` // RFC3339
}

// UnreadResponse 未读计数响应。
type UnreadResponse struct {
	Like    int64 `json:"like"`
	Follow  int64 `json:"follow"`
	Comment int64 `json:"comment"`
}
