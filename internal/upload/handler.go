package upload

import (
	"strings"

	"redbook/internal/pkg/errcode"
	"redbook/internal/pkg/response"

	"github.com/gin-gonic/gin"
)

// UploadHandler 文件上传处理器。
type UploadHandler struct {
	service *UploadService
}

// NewUploadHandler 创建上传处理器。
func NewUploadHandler(service *UploadService) *UploadHandler {
	return &UploadHandler{service: service}
}

// UploadResponse 上传响应。
type UploadResponse struct {
	URL string `json:"url"` // 文件访问路径
}

// UploadImage 上传图片。
//
//	POST /api/upload/image
//	Header: Authorization: Bearer <access_token>
//	Content-Type: multipart/form-data
//	Body: file (图片文件)
func (h *UploadHandler) UploadImage(c *gin.Context) {
	file, err := c.FormFile("file")
	if err != nil {
		response.ErrorWithMsg(c, errcode.ErrInvalidParam, "file is required")
		return
	}

	url, err := h.service.SaveImage(c, file)
	if err != nil {
		if strings.Contains(err.Error(), "too large") {
			response.Error(c, errcode.ErrFileTooBig)
			return
		}
		if strings.Contains(err.Error(), "unsupported") {
			response.Error(c, errcode.ErrFileInvalid)
			return
		}
		response.Error(c, errcode.ErrUploadFail)
		return
	}

	response.Success(c, UploadResponse{URL: url})
}
