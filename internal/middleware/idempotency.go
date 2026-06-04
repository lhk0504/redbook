package middleware

import (
	"bytes"
	"crypto/md5"
	"encoding/hex"
	"fmt"
	"io"
	"redbook/internal/pkg/errcode"
	iredis "redbook/internal/pkg/redis"
	"redbook/internal/pkg/response"
	"time"

	"github.com/gin-gonic/gin"
)

func Idempotency() gin.HandlerFunc {
	return func(ctx *gin.Context) {
		body, _ := io.ReadAll(ctx.Request.Body)
		ctx.Request.Body = io.NopCloser(bytes.NewReader(body))

		claims := GetClaims(ctx)
		raw := fmt.Sprintf("%d|%s|%s", claims.UserID, ctx.Request.URL.Path, body)
		hash := md5.Sum([]byte(raw))
		key := "idemp:" + hex.EncodeToString(hash[:])

		ok, err := iredis.Client.SetNX(ctx, key, 1, 100*time.Second).Result()
		if err != nil {
			response.Error(ctx, errcode.ErrInternal)
			ctx.Abort()
			return
		}
		if !ok {
			response.Error(ctx, errcode.ErrAlreadySubmit)
			ctx.Abort()
			return
		}

		ctx.Next()
	}
}
