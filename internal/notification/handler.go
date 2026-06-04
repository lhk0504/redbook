package notification

import (
	"redbook/internal/middleware"
	"redbook/internal/pkg/errcode"
	"redbook/internal/pkg/response"
	"strconv"

	"github.com/gin-gonic/gin"
)

type NotificationHandler struct {
	service *NotificationService
	sse     *SSEManager
}

func NewNotificationHandler(service *NotificationService, sse *SSEManager) *NotificationHandler {
	return &NotificationHandler{service: service, sse: sse}
}
// GetNotifications 获取通知列表。
//
//	GET /api/notification?cursor=0&limit=20
func (h *NotificationHandler) GetNotifications(c *gin.Context) {
	claims := middleware.GetClaims(c)
	if claims == nil {
		response.Error(c, errcode.ErrUnauthorized)
		return
	}
	cursor, _ := strconv.ParseInt(c.DefaultQuery("cursor", "0"), 10, 64)
	limit, _ := strconv.Atoi(c.DefaultQuery("limit", "20"))
	if limit <= 0 || limit > 50 {
		limit = 20
	}
	notifications, nextCursor, hasMore, err := h.service.GetNotifications(c, claims.UserID, cursor, limit)
	if err != nil {
		response.Error(c, errcode.ErrInternal)
		return
	}
	response.CursorPaginated(c, notifications, nextCursor, hasMore)
}

// GetUnread 获取未读通知计数。
//
//	GET /api/notification/unread
func (h *NotificationHandler) GetUnread(c *gin.Context) {
	claims := middleware.GetClaims(c)
	if claims == nil {
		response.Error(c, errcode.ErrUnauthorized)
		return
	}
	unread, err := h.service.GetUnread(c, claims.UserID)
	if err != nil {
		response.Error(c, errcode.ErrInternal)
		return
	}

	response.Success(c, unread)
}

// MarkAllRead 标记全部已读。
//
//	POST /api/notification/read-all
func (h *NotificationHandler) MarkAllRead(c *gin.Context) {
	claims := middleware.GetClaims(c)
	if claims == nil {
		response.Error(c, errcode.ErrUnauthorized)
		return
	}
	if err := h.service.MarkAllRead(c, claims.UserID); err != nil {
		response.Error(c, errcode.ErrInternal)
		return
	}

	response.Success(c, nil)
}

// Stream SSE 实时通知推送。
//
//	GET /api/notification/stream
func (h *NotificationHandler) Stream(c *gin.Context) {
	h.sse.HandleSSE(c)
}
