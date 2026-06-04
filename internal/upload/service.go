package upload

import (
	"fmt"
	"io"
	"mime/multipart"
	"os"
	"path/filepath"
	"strings"
	"time"

	"redbook/internal/pkg/snowflake"

	"github.com/gin-gonic/gin"
)

var allowedExts = map[string]bool{
	".jpg":  true,
	".jpeg": true,
	".png":  true,
	".webp": true,
}

// UploadService 文件上传服务。
type UploadService struct {
	basePath string
	maxSize  int64
}

// NewUploadService 创建上传服务。
func NewUploadService(basePath string, maxSize int64) *UploadService {
	return &UploadService{basePath: basePath, maxSize: maxSize}
}

// SaveImage 保存图片文件到本地。
// 返回相对路径（如 /uploads/2026/05/30/123.jpg），供前端拼接域名使用。
func (s *UploadService) SaveImage(c *gin.Context, file *multipart.FileHeader) (string, error) {
	// 1. 校验文件大小
	if file.Size > s.maxSize {
		return "", fmt.Errorf("file too large: %d bytes (max %d)", file.Size, s.maxSize)
	}

	// 2. 校验文件扩展名
	ext := strings.ToLower(filepath.Ext(file.Filename))
	if !allowedExts[ext] {
		return "", fmt.Errorf("unsupported file type: %s", ext)
	}

	// 3. 构建存储路径 YYYY/MM/DD/{id}.{ext}
	// basePath 已经是 ./uploads，不需要再拼 uploads 前缀
	now := time.Now()
	relDir := filepath.Join(
		fmt.Sprintf("%04d", now.Year()),
		fmt.Sprintf("%02d", now.Month()),
		fmt.Sprintf("%02d", now.Day()),
	)
	absDir := filepath.Join(s.basePath, relDir)

	// 4. 创建目录
	if err := os.MkdirAll(absDir, 0755); err != nil {
		return "", fmt.Errorf("create dir: %w", err)
	}

	// 5. 生成文件名（Snowflake ID）
	filename := fmt.Sprintf("%d%s", snowflake.GenID(), ext)
	absPath := filepath.Join(absDir, filename)

	// 6. 保存文件
	src, err := file.Open()
	if err != nil {
		return "", fmt.Errorf("open uploaded file: %w", err)
	}
	defer src.Close()

	dst, err := os.Create(absPath)
	if err != nil {
		return "", fmt.Errorf("create file: %w", err)
	}
	defer dst.Close()

	if _, err := io.Copy(dst, src); err != nil {
		return "", fmt.Errorf("save file: %w", err)
	}

	// 7. 返回 URL 路径（前端直接用作 img src）
	return "/uploads/" + filepath.Join(relDir, filename), nil
}
