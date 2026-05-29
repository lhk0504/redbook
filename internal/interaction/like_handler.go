package interaction

import (
	"redbook/internal/pkg/errcode"
	"redbook/internal/pkg/response"

	"github.com/gin-gonic/gin"
)

type LikeHandler struct {
	likeService *LikeService
}

func NewLikeHandler(likeService *LikeService) *LikeHandler {
	return &LikeHandler{likeService: likeService}
}

// Like 点赞/取消点赞。
//
//	POST /api/like
//	Header: Authorization: Bearer <access_token>
//	Body: { "note_id": 123, "action": 1 }  // 1点赞 2取消
func (h *LikeHandler) Like(c *gin.Context) {
	var req LikeRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.ErrorWithMsg(c, errcode.ErrInvalidParam, err.Error())
		return
	}

	resp, err := h.likeService.Like(c, &req)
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

// IsLiked 查询是否已点赞。
//
//	POST /api/like/status
//	Header: Authorization: Bearer <access_token>
//	Body: { "note_id": 123 }
func (h *LikeHandler) IsLiked(c *gin.Context) {
	var req struct {
		NoteID int64 `json:"note_id" binding:"required"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		response.ErrorWithMsg(c, errcode.ErrInvalidParam, err.Error())
		return
	}

	resp, err := h.likeService.IsLiked(c, req.NoteID)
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
