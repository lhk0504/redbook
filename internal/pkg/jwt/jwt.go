// Package jwt 提供 JWT 双 Token（access + refresh）的创建与解析。
//
// 设计要点：
//   - access token  短存活（30min），用于 API 鉴权
//   - refresh token 长存活（7d），用于换取新 access token
//   - 每个 token 携带 jti（JWT ID），由 Redis 白名单控制有效期
//   - 登出 / 改密码 / 封号时从 Redis 删除相应 token 即可立即使其失效
package jwt

import (
	"fmt"
	"strconv"
	"time"

	"redbook/config"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
)

// Claims 自定义 JWT 声明，嵌入标准声明。
// JTI 用于 Redis 白名单校验（EXISTS access|refresh:{uid}:{jti}）。
type Claims struct {
	JTI      string `json:"jti"`      // JWT ID，Redis 白名单的 key 组成部分
	UserID   int64  `json:"user_id"` // 用户 Snowflake ID（内部主标识）
	UID      string `json:"uid"`     // 用户小红书号（对外展示）
	Phone    string `json:"phone"`   // 手机号
	jwt.RegisteredClaims
}

// TokenPair 登录 / 刷新后返回的 token 对。
type TokenPair struct {
	AccessToken  string `json:"access_token"`
	RefreshToken string `json:"refresh_token"`
	ExpiresIn    int64  `json:"expires_in"` // access token 有效期（秒）
}

// CreateAccessToken 生成 access token（短有效期）。
func CreateAccessToken(userID int64, uid, phone string) (string, *Claims, error) {
	cfg := config.Conf.JWT
	return create(userID, uid, phone, cfg.AccessSecret, time.Duration(cfg.AccessExpire)*time.Minute)
}

// CreateRefreshToken 生成 refresh token（长有效期）。
func CreateRefreshToken(userID int64, uid, phone string) (string, *Claims, error) {
	cfg := config.Conf.JWT
	return create(userID, uid, phone, cfg.RefreshSecret, time.Duration(cfg.RefreshExpire)*time.Minute)
}

// CreateTokenPair 同时生成 access + refresh token 对。
func CreateTokenPair(userID int64, uid, phone string) (*TokenPair, *Claims, *Claims, error) {
	accessToken, accessClaims, err := CreateAccessToken(userID, uid, phone)
	if err != nil {
		return nil, nil, nil, err
	}

	refreshToken, refreshClaims, err := CreateRefreshToken(userID, uid, phone)
	if err != nil {
		return nil, nil, nil, err
	}

	return &TokenPair{
		AccessToken:  accessToken,
		RefreshToken: refreshToken,
		ExpiresIn:    int64(config.Conf.JWT.AccessExpire * 60),
	}, accessClaims, refreshClaims, nil
}

// ParseAccessToken 解析并验证 access token。
func ParseAccessToken(tokenString string) (*Claims, error) {
	return parse(tokenString, config.Conf.JWT.AccessSecret)
}

// ParseRefreshToken 解析并验证 refresh token。
func ParseRefreshToken(tokenString string) (*Claims, error) {
	return parse(tokenString, config.Conf.JWT.RefreshSecret)
}

// —— 内部函数 ————————————————————————————————————————————

// create 签发一个 JWT token。
// secret：签名密钥；ttl：有效期。
// 每个 token 自动生成唯一 jti，用于 Redis 白名单追踪。
func create(userID int64, uid, phone, secret string, ttl time.Duration) (string, *Claims, error) {
	now := time.Now()
	claims := &Claims{
		JTI:      uuid.NewString(),
		UserID:   userID,
		UID:      uid,
		Phone:    phone,
		RegisteredClaims: jwt.RegisteredClaims{
			ExpiresAt: jwt.NewNumericDate(now.Add(ttl)),
			IssuedAt:  jwt.NewNumericDate(now),
			NotBefore: jwt.NewNumericDate(now),
			Issuer:    "redbook",
			Subject:   strconv.FormatInt(userID, 10),
		},
	}

	token := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
	tokenString, err := token.SignedString([]byte(secret))
	if err != nil {
		return "", nil, fmt.Errorf("sign token: %w", err)
	}
	return tokenString, claims, nil
}

// parse 解析并验证 JWT token 的签名和有效期。
func parse(tokenString, secret string) (*Claims, error) {
	token, err := jwt.ParseWithClaims(tokenString, &Claims{}, func(t *jwt.Token) (interface{}, error) {
		if _, ok := t.Method.(*jwt.SigningMethodHMAC); !ok {
			return nil, fmt.Errorf("unexpected signing method: %v", t.Header["alg"])
		}
		return []byte(secret), nil
	})
	if err != nil {
		return nil, fmt.Errorf("parse token: %w", err)
	}

	claims, ok := token.Claims.(*Claims)
	if !ok || !token.Valid {
		return nil, fmt.Errorf("invalid token")
	}
	return claims, nil
}
