// Package response 提供统一的 HTTP 响应封装，确保所有接口返回一致的 JSON 格式。
//
//	格式: { "code": 0, "message": "ok", "data": {...} }
//
// 提供四种响应方式：
//   - Success     — 普通成功响应
//   - Error       — 业务错误响应（使用预定义错误码）
//   - ErrorWithMsg — 带自定义消息的错误响应
//   - Paginated   — 传统分页响应（page + pageSize + total）
//   - CursorPaginated — 游标分页响应（nextCursor + hasMore，适合 Feed 流）
package response

import (
	"net/http"

	"redbook/internal/pkg/errcode"

	"github.com/gin-gonic/gin"
)

// Response 标准 JSON 响应结构体，所有接口均返回此格式。
type Response struct {
	Code    int         `json:"code"`              // 业务错误码，0 表示成功
	Message string      `json:"message"`           // 错误信息，成功时返回 "ok"
	Data    interface{} `json:"data,omitempty"`    // 响应数据，可能为空（omitempty）
}

// PageData 分页数据结构，用于 Success 响应的 data 字段。
// 支持两种分页模式：
//   - 传统分页：使用 Page、PageSize、Total
//   - 游标分页：使用 NextCursor、HasMore（适合 Feed / 时间线场景）
type PageData struct {
	List       interface{} `json:"list"`                  // 当前页数据列表
	Total      int64       `json:"total"`                 // 总记录数（仅传统分页使用）
	Page       int         `json:"page"`                  // 当前页码（仅传统分页使用）
	PageSize   int         `json:"page_size"`             // 每页记录数（仅传统分页使用）
	NextCursor int64       `json:"next_cursor,omitempty"` // 下一页游标值（仅游标分页使用）
	HasMore    bool        `json:"has_more"`              // 是否还有更多数据（仅游标分页使用）
}

// Success 返回成功响应，HTTP 状态码 200。
// data 为任意类型的响应数据，可以是结构体、数组、nil 等。
func Success(c *gin.Context, data interface{}) {
	c.JSON(http.StatusOK, Response{
		Code:    errcode.OK.Code,
		Message: errcode.OK.Message,
		Data:    data,
	})
}

// Error 返回业务错误响应，HTTP 状态码由 err.HTTP 决定。
// err 必须为 errcode 包中预定义的错误实例。
func Error(c *gin.Context, err *errcode.Error) {
	c.JSON(err.HTTP, Response{
		Code:    err.Code,
		Message: err.Message,
	})
}

// ErrorWithMsg 返回自定义消息的错误响应。
// err 决定 HTTP 状态码和错误码，msg 覆盖默认错误消息。
// 适用于需要动态拼接错误信息的场景（如："手机号 138xxxx 未注册"）。
func ErrorWithMsg(c *gin.Context, err *errcode.Error, msg string) {
	c.JSON(err.HTTP, Response{
		Code:    err.Code,
		Message: msg,
	})
}

// Paginated 返回传统分页响应，适用于列表场景（如粉丝列表、评论列表）。
//
//	data:     当前页数据
//	total:    总记录数
//	page:     当前页码（从 1 开始）
//	pageSize: 每页记录数
func Paginated(c *gin.Context, data interface{}, total int64, page int, pageSize int) {
	c.JSON(http.StatusOK, Response{
		Code:    errcode.OK.Code,
		Message: errcode.OK.Message,
		Data: PageData{
			List:     data,
			Total:    total,
			Page:     page,
			PageSize: pageSize,
		},
	})
}

// CursorPaginated 返回游标分页响应，适用于 Feed 流等无限滚动场景。
// 相比传统分页，游标分页能避免新增数据导致的重复/偏移问题。
//
//	data:       当前页数据
//	nextCursor: 下一页的起始游标（取最后一条记录的 ID 或时间戳）
//	hasMore:    是否还有更多数据
func CursorPaginated(c *gin.Context, data interface{}, nextCursor int64, hasMore bool) {
	c.JSON(http.StatusOK, Response{
		Code:    errcode.OK.Code,
		Message: errcode.OK.Message,
		Data: PageData{
			List:       data,
			NextCursor: nextCursor,
			HasMore:    hasMore,
		},
	})
}
