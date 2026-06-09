package user

// CreateUserRequest 注册请求体。
type CreateUserRequest struct {
	Phone    string `json:"phone"    binding:"required,len=11"`
	Password string `json:"password" binding:"required,min=6"`
}

// LoginRequest 登录请求体。
type LoginRequest struct {
	Phone    string `json:"phone"    binding:"required,len=11"` // 手机号（11 位）
	Password string `json:"password" binding:"required,min=6"`  // 密码（至少 6 位）
}

// LoginResponse 登录 / 刷新响应体（两者共用同一结构）。
type LoginResponse struct {
	ID           int64  `json:"id"`            // 用户 ID（Snowflake）
	UID          string `json:"uid"`           // 小红书号
	Nickname     string `json:"nickname"`      // 昵称
	Avatar       string `json:"avatar"`        // 头像
	AccessToken  string `json:"access_token"`  // 短期 token（30min）
	RefreshToken string `json:"refresh_token"` // 长期 token（7d）
}

// RefreshRequest 刷新 token 请求体。
// 前端在 access token 过期（401）时，自动携带 refresh token 调用此接口。
type RefreshRequest struct {
	RefreshToken string `json:"refresh_token" binding:"required"` // 登录时返回的 refresh token
}

// UserInfoResponse 用户公开信息（供其他模块调用）。
type UserInfoResponse struct {
	ID       int64  `json:"id"`       // 用户 ID
	UID      string `json:"uid"`      // 小红书号
	Nickname string `json:"nickname"` // 昵称
	Avatar   string `json:"avatar"`   // 头像
	Gender   int8   `json:"gender"`   // 0未知 1男 2女
	Bio      string `json:"bio"`      // 个人简介
}

// EditProfileRequest 编辑资料请求体。
type EditProfileRequest struct {
	Nickname string `json:"nickname"`                    // 昵称
	Avatar   string `json:"avatar"`                      // 头像 URL
	Gender   *int8  `json:"gender"`                      // 0未知 1男 2女（指针区分未传和0）
	Birthday string `json:"birthday"`                    // 生日，格式 YYYY-MM-DD
	Bio      string `json:"bio"      binding:"max=255"`  // 个人简介
}

// UserProfileResponse 用户主页信息（含计数 + 关系状态）。
type UserProfileResponse struct {
	UID            string `json:"uid"`             // 小红书号
	Nickname       string `json:"nickname"`        // 昵称
	Avatar         string `json:"avatar"`          // 头像
	Gender         int8   `json:"gender"`          // 0未知 1男 2女
	Bio            string `json:"bio"`             // 个人简介
	NoteCount      uint   `json:"note_count"`      // 笔记数
	FollowerCount  uint   `json:"follower_count"`  // 粉丝数
	FollowingCount uint   `json:"following_count"` // 关注数
	LikedCount     uint   `json:"liked_count"`     // 获赞数
	CollectedCount uint   `json:"collected_count"` // 被收藏数
	IsFollowing    bool   `json:"is_following"`    // 我是否关注了 ta
	IsFollowedBy   bool   `json:"is_followed_by"`  // ta 是否关注了我
	IsMutual       bool   `json:"is_mutual"`       // 是否互关
}
