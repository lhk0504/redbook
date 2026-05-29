package note

import (
	"strconv"

	"redbook/internal/pkg/errcode"
	"redbook/internal/pkg/response"

	"github.com/gin-gonic/gin"
)

// GetNoteDetail 查询笔记详情（公开接口，无需登录）。
//
//	GET /api/note/:id
//
// 三级缓存策略：Bloom Filter → Redis Cache → MySQL。
func (h *NoteHandler) GetNoteDetail(c *gin.Context) {
	noteID, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		response.ErrorWithMsg(c, errcode.ErrInvalidParam, "invalid note id")
		return
	}

	resp, err := h.noteService.GetNoteDetail(c, noteID)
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

// GetUserNotes 查询用户笔记列表（公开接口，游标分页）。
//
//	GET /api/user/:uid/notes?cursor=0&limit=10
//
// 基于 user:notes:{uid} ZSet + 批量缓存查询。
func (h *NoteHandler) GetUserNotes(c *gin.Context) {
	uid := c.Param("uid")
	if uid == "" {
		response.Error(c, errcode.ErrInvalidParam)
		return
	}

	cursor, _ := strconv.ParseInt(c.DefaultQuery("cursor", "0"), 10, 64)
	limit, _ := strconv.Atoi(c.DefaultQuery("limit", "10"))
	if limit <= 0 || limit > 50 {
		limit = 10
	}

	// uid 是小红书号，需要先查 user_id
	// 这里直接用 uid 作为 user_id（Snowflake ID 也是 int64）
	// 如果 uid 是短字符串号，需要先查 t_user 表转换
	uidInt, err := strconv.ParseInt(uid, 10, 64)
	if err != nil {
		response.ErrorWithMsg(c, errcode.ErrInvalidParam, "invalid uid")
		return
	}

	notes, nextCursor, hasMore, err := h.noteService.GetUserNotes(c, uidInt, cursor, limit)
	if err != nil {
		if e, ok := err.(*errcode.Error); ok {
			response.Error(c, e)
		} else {
			response.Error(c, errcode.ErrInternal)
		}
		return
	}

	response.CursorPaginated(c, notes, nextCursor, hasMore)
}

type NoteHandler struct {
	noteService *NoteService
}

func NewNoteHandler(noteService *NoteService) *NoteHandler {
	return &NoteHandler{noteService: noteService}
}

// CreateNote 发布笔记。
//
//	POST /api/note
//	Header: Authorization: Bearer <access_token>
//	Body: { "title": "...", "content": "...", "images": [...], "tags": [...], "topic_ids": [...] }
func (h *NoteHandler) CreateNote(c *gin.Context) {
	var req CreateNoteRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.ErrorWithMsg(c, errcode.ErrInvalidParam, err.Error())
		return
	}

	noteID, err := h.noteService.PublishNote(c, &req)
	if err != nil {
		if e, ok := err.(*errcode.Error); ok {
			response.Error(c, e)
		} else {
			response.Error(c, errcode.ErrInternal)
		}
		return
	}

	response.Success(c, NoteResponse{NoteID: noteID})
}

// SaveDraft 保存草稿。
//
//	POST /api/note/draft
//	Header: Authorization: Bearer <access_token>
//	Body: 同发布笔记
func (h *NoteHandler) SaveDraft(c *gin.Context) {
	var req CreateNoteRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.ErrorWithMsg(c, errcode.ErrInvalidParam, err.Error())
		return
	}

	noteID, err := h.noteService.SaveDraft(c, &req)
	if err != nil {
		if e, ok := err.(*errcode.Error); ok {
			response.Error(c, e)
		} else {
			response.Error(c, errcode.ErrInternal)
		}
		return
	}

	response.Success(c, NoteResponse{NoteID: noteID})
}

// PublishDraft 草稿转发布。
//
//	PUT /api/note/:id/publish
//	Header: Authorization: Bearer <access_token>
func (h *NoteHandler) PublishDraft(c *gin.Context) {
	noteID, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		response.ErrorWithMsg(c, errcode.ErrInvalidParam, "invalid note id")
		return
	}

	if err := h.noteService.DraftToPublish(c, noteID); err != nil {
		if e, ok := err.(*errcode.Error); ok {
			response.Error(c, e)
		} else {
			response.Error(c, errcode.ErrInternal)
		}
		return
	}

	response.Success(c, gin.H{"message": "published"})
}
