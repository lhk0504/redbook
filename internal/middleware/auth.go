package middleware

import (
	"strings"

	"redbook/internal/pkg/cache"
	"redbook/internal/pkg/errcode"
	redjwt "redbook/internal/pkg/jwt"
	"redbook/internal/pkg/redis"
	"redbook/internal/pkg/response"

	"github.com/gin-gonic/gin"
)

// ctxKeyClaims 是存储在 gin.Context 中的 JWT Claims 的 key。
// 业务 handler 通过 middleware.GetClaims(c) 获取当前登录用户信息。
const ctxKeyClaims = "jwt_claims"

// Auth 返回 JWT 认证中间件。
//
// 认证链路：
//  1. 从 Header 提取 Bearer token
//  2. 解析并验证 JWT 签名 + 有效期
//  3. 检查 Redis 白名单（EXISTS access:{uid}:{jti}）
//  4. 通过后将 claims 注入 context，供后续 handler 使用
//
// 失败时返回 401 Unauthorized，前端拦截后调用 refresh 接口。
func Auth() gin.HandlerFunc {
	return func(c *gin.Context) {
		// 1. 提取 Authorization 头
		authHeader := c.GetHeader("Authorization")
		if authHeader == "" {
			response.Error(c, errcode.ErrUnauthorized)
			c.Abort()
			return
		}

		// 2. 解析 "Bearer <token>" 格式
		parts := strings.SplitN(authHeader, " ", 2)
		if len(parts) != 2 || parts[0] != "Bearer" {
			response.Error(c, errcode.ErrTokenInvalid)
			c.Abort()
			return
		}
		tokenString := parts[1]

		// 3. 解析 JWT（验证签名 + 有效期）
		claims, err := redjwt.ParseAccessToken(tokenString)
		if err != nil {
			// JWT 过期或签名错误 → 401
			response.Error(c, errcode.ErrTokenExpired)
			c.Abort()
			return
		}

		// 4. 检查 Redis 白名单：access token 必须存在
		accessKey := cache.AccessKey(claims.UID, claims.JTI)
		exists, err := redis.Client.Exists(c, accessKey).Result()
		if err != nil {
			response.Error(c, errcode.ErrRedis)
			c.Abort()
			return
		}
		if exists == 0 {
			// token 已被登出删除 → 401
			response.Error(c, errcode.ErrTokenBlacklisted)
			c.Abort()
			return
		}

		// 5. 将 claims 注入 context，供 handler 使用
		c.Set(ctxKeyClaims, claims)
		c.Next()
	}
}

// GetClaims 从 gin.Context 中取出当前登录用户的 JWT Claims。
// 仅在 Auth 中间件之后的 handler 中使用。
func GetClaims(c *gin.Context) *redjwt.Claims {
	val, ok := c.Get(ctxKeyClaims)
	if !ok {
		return nil
	}
	claims, _ := val.(*redjwt.Claims)
	return claims
}
