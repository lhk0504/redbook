package social

import (
	"strconv"

	"redbook/internal/pkg/errcode"
	"redbook/internal/pkg/response"

	"github.com/gin-gonic/gin"
)

type SocialHandler struct {
	service *SocialService
}

func NewSocialHandler(service *SocialService) *SocialHandler {
	return &SocialHandler{service: service}
}

// Follow 关注/取关。
//
//	POST /api/user/:id/follow
//	Header: Authorization: Bearer <access_token>
//	Body: { "action": 1 }  // 1关注 2取关
func (h *SocialHandler) Follow(c *gin.Context) {
	targetID, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		response.ErrorWithMsg(c, errcode.ErrInvalidParam, "invalid user id")
		return
	}

	var req FollowRequest
	req.TargetID = targetID
	if err := c.ShouldBindJSON(&req); err != nil {
		response.ErrorWithMsg(c, errcode.ErrInvalidParam, err.Error())
		return
	}

	resp, err := h.service.Follow(c, &req)
	if err != nil {
		if e, ok := err.(*errcode.Error); ok {
			response.Error(c, e)
		} else {
			response.Error(c, errcode.ErrInternal)
		}
		return
	}

	response.Success(c, resp)
}

// GetFollowStatus 查询关注状态。
//
//	GET /api/user/:id/follow/status
//	Header: Authorization: Bearer <access_token>
func (h *SocialHandler) GetFollowStatus(c *gin.Context) {
	targetID, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		response.ErrorWithMsg(c, errcode.ErrInvalidParam, "invalid user id")
		return
	}

	resp, err := h.service.GetFollowStatus(c, targetID)
	if err != nil {
		if e, ok := err.(*errcode.Error); ok {
			response.Error(c, e)
		} else {
			response.Error(c, errcode.ErrInternal)
		}
		return
	}

	response.Success(c, resp)
}

// GetFollowingList 关注列表。
//
//	GET /api/user/:id/following?cursor=0&limit=20
func (h *SocialHandler) GetFollowingList(c *gin.Context) {
	targetID, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		response.ErrorWithMsg(c, errcode.ErrInvalidParam, "invalid user id")
		return
	}

	cursor, _ := strconv.ParseInt(c.DefaultQuery("cursor", "0"), 10, 64)
	limit, _ := strconv.Atoi(c.DefaultQuery("limit", "20"))
	if limit <= 0 || limit > 50 {
		limit = 20
	}

	users, nextCursor, hasMore, err := h.service.GetFollowingList(c, targetID, cursor, limit)
	if err != nil {
		if e, ok := err.(*errcode.Error); ok {
			response.Error(c, e)
		} else {
			response.Error(c, errcode.ErrInternal)
		}
		return
	}

	response.CursorPaginated(c, users, nextCursor, hasMore)
}

// GetFollowerList 粉丝列表。
//
//	GET /api/user/:id/followers?cursor=0&limit=20
func (h *SocialHandler) GetFollowerList(c *gin.Context) {
	targetID, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		response.ErrorWithMsg(c, errcode.ErrInvalidParam, "invalid user id")
		return
	}

	cursor, _ := strconv.ParseInt(c.DefaultQuery("cursor", "0"), 10, 64)
	limit, _ := strconv.Atoi(c.DefaultQuery("limit", "20"))
	if limit <= 0 || limit > 50 {
		limit = 20
	}

	users, nextCursor, hasMore, err := h.service.GetFollowerList(c, targetID, cursor, limit)
	if err != nil {
		if e, ok := err.(*errcode.Error); ok {
			response.Error(c, e)
		} else {
			response.Error(c, errcode.ErrInternal)
		}
		return
	}

	response.CursorPaginated(c, users, nextCursor, hasMore)
}

// Block 拉黑/解除拉黑。
//
//	POST /api/user/:id/block
//	Header: Authorization: Bearer <access_token>
//	Body: { "action": 1 }  // 1拉黑 2解除
func (h *SocialHandler) Block(c *gin.Context) {
	targetID, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		response.ErrorWithMsg(c, errcode.ErrInvalidParam, "invalid user id")
		return
	}

	var req BlacklistRequest
	req.TargetID = targetID
	if err := c.ShouldBindJSON(&req); err != nil {
		response.ErrorWithMsg(c, errcode.ErrInvalidParam, err.Error())
		return
	}

	resp, err := h.service.Block(c, &req)
	if err != nil {
		if e, ok := err.(*errcode.Error); ok {
			response.Error(c, e)
		} else {
			response.Error(c, errcode.ErrInternal)
		}
		return
	}

	response.Success(c, resp)
}
