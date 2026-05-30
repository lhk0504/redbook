package social

// FollowRequest 关注/取关请求。
type FollowRequest struct {
	TargetID int64 `json:"target_id" binding:"required"`          // 目标用户 ID
	Action   int8  `json:"action"    binding:"required,oneof=1 2"` // 1关注 2取关
}

// FollowResponse 关注/取关响应。
type FollowResponse struct {
	TargetID int64 `json:"target_id"`
	Action   int8  `json:"action"` // 1关注 2取关
}

// FollowStatusResponse 关注状态查询。
type FollowStatusResponse struct {
	TargetUserID int64 `json:"target_user_id"`
	IsFollowing  bool  `json:"is_following"`  // 我是否关注 ta
	IsFollowedBy bool  `json:"is_followed_by"` // ta 是否关注我
	IsMutual     bool  `json:"is_mutual"`     // 是否互关
}

// BlacklistRequest 拉黑/解除拉黑请求。
type BlacklistRequest struct {
	TargetID int64 `json:"target_id" binding:"required"`          // 目标用户 ID
	Action   int8  `json:"action"    binding:"required,oneof=1 2"` // 1拉黑 2解除
}

// BlacklistResponse 拉黑/解除响应。
type BlacklistResponse struct {
	TargetID int64 `json:"target_id"`
	Action   int8  `json:"action"` // 1拉黑 2解除
}

// FollowListResponse 关注/粉丝列表项。
type FollowListResponse struct {
	UserID   int64  `json:"user_id"`
	UID      string `json:"uid"`
	Nickname string `json:"nickname"`
	Avatar   string `json:"avatar"`
	Bio      string `json:"bio"`
}
