// Package errcode 定义统一的业务错误码体系，所有 API 错误均使用此包中的预定义错误。
//
// 错误码分段规则：
//
//	0       — 成功
//	10001~10099 — 请求参数错误
//	10101~10199 — 认证/授权错误
//	10201~10299 — 业务逻辑错误
//	10301~10399 — 系统/基础设施错误
//	10401~10499 — 限流错误
//
// 每个错误含三个属性：
//
//	Code    — 业务错误码（前端可根据此码做差异化处理）
//	Message — 默认错误消息（英文常量，生产环境可由 i18n 转换）
//	HTTP    — 建议的 HTTP 状态码
//
// 使用方式：
//
//	handler 层判错后直接 response.Error(c, errcode.ErrUserNotFound)
//	需要动态消息时使用 response.ErrorWithMsg(c, errcode.ErrInvalidParam, "age must > 0")
package errcode

import "net/http"

// Error 业务错误类型，同时实现了 error 接口和 JSON 序列化。
type Error struct {
	Code    int    `json:"code"`    // 业务错误码
	Message string `json:"message"` // 错误描述（英文）
	HTTP    int    `json:"-"`       // HTTP 状态码（不序列化到 JSON）
}

// Error 实现 error 接口，返回错误消息文本。
func (e *Error) Error() string {
	return e.Message
}

// New 创建一个新的 Error 实例。通常不直接调用，而是使用下方预定义的全局变量。
func New(code int, message string, http int) *Error {
	return &Error{Code: code, Message: message, HTTP: http}
}

// ============================================================
// 预定义错误实例
// ============================================================

var (
	// ---------- 通用 ----------
	// OK 表示请求成功，code=0。
	OK = New(0, "ok", http.StatusOK)

	// ---------- 参数错误 100xx ----------
	ErrInvalidParam  = New(10001, "invalid param", http.StatusBadRequest)                   // 通用参数不合法
	ErrEmptyPhone    = New(10002, "phone cannot be empty", http.StatusBadRequest)           // 手机号为空
	ErrInvalidPhone  = New(10003, "invalid phone format", http.StatusBadRequest)            // 手机号格式非法
	ErrEmptyPassword = New(10004, "password cannot be empty", http.StatusBadRequest)        // 密码为空
	ErrEmptyCode     = New(10005, "verify code cannot be empty", http.StatusBadRequest)     // 验证码为空
	ErrInvalidGender = New(10006, "invalid gender value", http.StatusBadRequest)            // 性别值非法
	ErrEmptyContent  = New(10007, "content cannot be empty", http.StatusBadRequest)         // 正文为空
	ErrEmptyComment  = New(10008, "comment content cannot be empty", http.StatusBadRequest) // 评论内容为空
	ErrEmptyReason   = New(10009, "report reason cannot be empty", http.StatusBadRequest)   // 举报原因为空

	// ---------- 认证错误 101xx ----------
	ErrUnauthorized     = New(10101, "unauthorized", http.StatusUnauthorized)           // 未认证（无 token）
	ErrTokenExpired     = New(10102, "token expired", http.StatusUnauthorized)          // token 已过期
	ErrTokenInvalid     = New(10103, "invalid token", http.StatusUnauthorized)          // token 格式或签名无效
	ErrTokenBlacklisted = New(10104, "token has been revoked", http.StatusUnauthorized) // token 已被加入黑名单（主动登出后）

	// ---------- 业务错误 102xx ----------
	// 用户相关
	ErrUserExist        = New(10225, "user is existed", http.StatusConflict)
	ErrUserNotFound     = New(10201, "user not found", http.StatusNotFound)                              // 用户不存在
	ErrUserExists       = New(10202, "phone already registered", http.StatusConflict)                    // 手机号已注册
	ErrPasswordWrong    = New(10203, "wrong password", http.StatusUnauthorized)                          // 密码错误
	ErrCodeWrong        = New(10204, "verify code incorrect", http.StatusBadRequest)                     // 验证码不正确
	ErrCodeExpired      = New(10205, "verify code expired", http.StatusBadRequest)                       // 验证码已过期
	ErrCodeSendFrequent = New(10206, "send too frequently, try again later", http.StatusTooManyRequests) // 验证码发送过于频繁
	ErrUserDisabled     = New(10223, "user account is disabled", http.StatusForbidden)                   // 用户被禁用
	ErrAlreadySubmit    = New(10205, "请求已提交", http.StatusBadRequest)                                     // 验证码不正确

	// 笔记相关
	ErrNoteNotFound     = New(10207, "note not found", http.StatusNotFound)                      // 笔记不存在
	ErrNoteNotOwner     = New(10208, "you are not the owner of this note", http.StatusForbidden) // 非笔记作者
	ErrSensitiveContent = New(10224, "content contains sensitive words", http.StatusBadRequest)  // 内容违规

	// 评论相关
	ErrCommentNotFound = New(10209, "comment not found", http.StatusNotFound) // 评论不存在

	// 互动相关
	ErrAlreadyLiked     = New(10210, "already liked", http.StatusConflict)       // 已点赞（重复操作）
	ErrNotLiked         = New(10211, "not liked yet", http.StatusBadRequest)     // 尚未点赞（取消时）
	ErrAlreadyCollected = New(10212, "already collected", http.StatusConflict)   // 已收藏
	ErrNotCollected     = New(10213, "not collected yet", http.StatusBadRequest) // 尚未收藏

	// 社交相关
	ErrAlreadyFollowed  = New(10214, "already followed", http.StatusConflict)         // 已关注
	ErrNotFollowed      = New(10215, "not followed yet", http.StatusBadRequest)       // 尚未关注
	ErrCannotFollowSelf = New(10216, "cannot follow yourself", http.StatusBadRequest) // 不能关注自己
	ErrAlreadyBlocked   = New(10220, "already blocked", http.StatusConflict)          // 已拉黑
	ErrNotBlocked       = New(10221, "not blocked yet", http.StatusBadRequest)        // 尚未拉黑
	ErrCannotBlockSelf  = New(10222, "cannot block yourself", http.StatusBadRequest)  // 不能拉黑自己

	// 收藏夹相关
	ErrFolderNotFound = New(10217, "folder not found", http.StatusNotFound)                      // 收藏夹不存在
	ErrFolderNotOwner = New(10218, "you are not the owner of this folder", http.StatusForbidden) // 非收藏夹主人

	// 话题相关
	ErrTopicNotFound = New(10219, "topic not found", http.StatusNotFound) // 话题不存在

	// ---------- 系统错误 103xx ----------
	ErrInternal    = New(10301, "internal server error", http.StatusInternalServerError) // 未知内部错误
	ErrDB          = New(10302, "database error", http.StatusInternalServerError)        // 数据库操作失败
	ErrRedis       = New(10303, "redis error", http.StatusInternalServerError)           // Redis 操作失败
	ErrMQ          = New(10304, "message queue error", http.StatusInternalServerError)   // 消息队列操作失败
	ErrFileTooBig  = New(10305, "file too large", http.StatusRequestEntityTooLarge)      // 上传文件过大
	ErrFileInvalid = New(10306, "invalid file type", http.StatusBadRequest)              // 文件类型不支持
	ErrUploadFail  = New(10307, "upload failed", http.StatusInternalServerError)         // 上传失败
	ErrSearchFail  = New(10308, "search service error", http.StatusInternalServerError)  // 搜索引擎异常

	// ---------- 限流错误 104xx ----------
	ErrRateLimit = New(10401, "too many requests", http.StatusTooManyRequests) // 触发限流
)
