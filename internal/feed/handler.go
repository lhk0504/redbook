package feed

import (
	"strconv"

	"redbook/internal/pkg/errcode"
	"redbook/internal/pkg/response"

	"github.com/gin-gonic/gin"
)

// FeedHandler Feed 处理器。
type FeedHandler struct {
	service *FeedService
}

// NewFeedHandler 创建 Feed 处理器。
func NewFeedHandler(service *FeedService) *FeedHandler {
	return &FeedHandler{service: service}
}

// DiscoverFeed 发现页。
//
//	GET /api/feed/discover?cursor=0&limit=20
func (h *FeedHandler) DiscoverFeed(c *gin.Context) {
	cursor, _ := strconv.ParseInt(c.DefaultQuery("cursor", "0"), 10, 64)
	limit, _ := strconv.Atoi(c.DefaultQuery("limit", "20"))
	if limit <= 0 || limit > 50 {
		limit = 20
	}

	items, nextCursor, hasMore, err := h.service.DiscoverFeed(c, cursor, limit)
	if err != nil {
		if e, ok := err.(*errcode.Error); ok {
			response.Error(c, e)
		} else {
			response.Error(c, errcode.ErrInternal)
		}
		return
	}

	response.CursorPaginated(c, items, nextCursor, hasMore)
}

// GetHotList 获取热榜。
//
//	GET /api/feed/hot
func (h *FeedHandler) GetHotList(c *gin.Context) {
	hots, err := h.service.GetHotList(c)
	if err != nil {
		if e, ok := err.(*errcode.Error); ok {
			response.Error(c, e)
		} else {
			response.Error(c, errcode.ErrInternal)
		}
		return
	}

	response.Success(c, hots)
}

// FollowingFeed 关注流。
//
//	GET /api/feed/following?cursor=0&limit=20
//	Header: Authorization: Bearer <access_token>
func (h *FeedHandler) FollowingFeed(c *gin.Context) {
	cursor, _ := strconv.ParseInt(c.DefaultQuery("cursor", "0"), 10, 64)
	limit, _ := strconv.Atoi(c.DefaultQuery("limit", "20"))
	if limit <= 0 || limit > 50 {
		limit = 20
	}

	items, nextCursor, hasMore, err := h.service.FollowingFeed(c, cursor, limit)
	if err != nil {
		if e, ok := err.(*errcode.Error); ok {
			response.Error(c, e)
		} else {
			response.Error(c, errcode.ErrInternal)
		}
		return
	}

	response.CursorPaginated(c, items, nextCursor, hasMore)
}
