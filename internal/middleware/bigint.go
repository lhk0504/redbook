package middleware

import (
	"bytes"
	"encoding/json"
	"regexp"
	"strconv"

	"github.com/gin-gonic/gin"
)

// BigIntAsString 返回一个中间件，将 JSON 响应中的大整数字段转为字符串。
// 解决 JavaScript 无法精确处理 int64 的问题。
// 匹配 "field": 123456789012345678 格式，将数值转为 "field": "123456789012345678"。
func BigIntAsString() gin.HandlerFunc {
	// 匹配 JSON 中的 key:value 对，value 是超过 15 位的整数
	re := regexp.MustCompile(`("(?:id|user_id|note_id|followed_id|blocked_id|target_id|sender_id|author_id|parent_id|reply_to|reply_uid|folder_id|topic_id)":\s*)(\d{16,})`)

	return func(c *gin.Context) {
		// 用自定义 ResponseWriter 捕获响应体
		w := &bigintWriter{ResponseWriter: c.Writer, re: re}
		c.Writer = w
		c.Next()
	}
}

type bigintWriter struct {
	gin.ResponseWriter
	re *regexp.Regexp
}

func (w *bigintWriter) Write(b []byte) (int, error) {
	// 将超过 15 位的整数值转为字符串
	transformed := w.re.ReplaceAllFunc(b, func(match []byte) []byte {
		// 找到数值部分的起始位置
		idx := bytes.LastIndexByte(match, ':')
		if idx < 0 {
			return match
		}
		prefix := match[:idx+1]
		numPart := bytes.TrimSpace(match[idx+1:])

		// 验证是纯数字
		numStr := string(numPart)
		if _, err := strconv.ParseInt(numStr, 10, 64); err != nil {
			return match
		}

		// 转为字符串: 123 → "123"
		quoted, _ := json.Marshal(numStr)
		result := make([]byte, 0, len(prefix)+len(quoted)+1)
		result = append(result, prefix...)
		result = append(result, ' ')
		result = append(result, quoted...)
		return result
	})

	return w.ResponseWriter.Write(transformed)
}
