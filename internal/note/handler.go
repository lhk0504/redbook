package note

import (
	"strconv"

	"redbook/internal/pkg/errcode"
	"redbook/internal/pkg/response"

	"github.com/gin-gonic/gin"
)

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
