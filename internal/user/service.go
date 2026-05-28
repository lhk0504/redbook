package user

import (
	"context"
	"fmt"
	"strconv"
	"time"

	"redbook/internal/pkg/errcode"
	"redbook/internal/pkg/jwt"
	"redbook/internal/pkg/redis"
	"redbook/internal/pkg/snowflake"

	"golang.org/x/crypto/bcrypt"
)

type UserService struct {
	userRepo *UserRepository
}

func NewUserService(userRepo *UserRepository) *UserService {
	return &UserService{userRepo: userRepo}
}

// CreateUser 用户注册。
func (us *UserService) CreateUser(ctx context.Context, user *User) error {
	// 1. 检查手机号是否已注册
	exist, err := us.userRepo.QueryUserByPhone(ctx, user.Phone)
	if err != nil {
		return errcode.ErrDB
	}
	if exist != nil {
		return errcode.ErrUserExists
	}

	// 2. 密码 bcrypt 加密
	hashed, err := bcrypt.GenerateFromPassword([]byte(user.Password), bcrypt.DefaultCost)
	if err != nil {
		return errcode.ErrInternal
	}
	user.Password = string(hashed)

	// 3. 生成 Snowflake ID 和小红书号 UID
	user.ID = snowflake.GenID()
	user.UID = strconv.FormatInt(snowflake.GenID(), 10)

	// 4. 写入 MySQL
	if err := us.userRepo.CreateUser(ctx, user); err != nil {
		return errcode.ErrDB
	}
	return nil
}

// Login 用户登录，返回双 token。
//
// 链路：
//  1. 查 MySQL 获取用户信息
//  2. bcrypt 比较密码
//  3. 签发 access + refresh token（各自携带唯一 jti）
//  4. 将两个 token 的 jti 存入 Redis 白名单（TTL 与各自有效期一致）
//  5. 返回 TokenPair + 用户信息
func (us *UserService) Login(ctx context.Context, phone, password string) (*LoginResponse, error) {
	// 1. 查用户
	u, err := us.userRepo.QueryUserByPhone(ctx, phone)
	if err != nil {
		return nil, errcode.ErrDB
	}
	if u == nil {
		return nil, errcode.ErrUserNotFound
	}
	if u.Status != 1 {
		return nil, errcode.ErrUserDisabled
	}

	// 2. 验证密码
	if err := bcrypt.CompareHashAndPassword([]byte(u.Password), []byte(password)); err != nil {
		return nil, errcode.ErrPasswordWrong
	}

	// 3. 签发双 token
	pair, accessClaims, refreshClaims, err := jwt.CreateTokenPair(u.UID, u.Phone)
	if err != nil {
		return nil, errcode.ErrInternal
	}

	// 4. 将两个 token 的 jti 存入 Redis 白名单
	pipe := redis.Client.Pipeline()
	pipe.Set(ctx, fmt.Sprintf("access:%s:%s", u.UID, accessClaims.JTI), "1",
		time.Duration(accessClaims.ExpiresAt.Time.Sub(time.Now())))
	pipe.Set(ctx, fmt.Sprintf("refresh:%s:%s", u.UID, refreshClaims.JTI), "1",
		time.Duration(refreshClaims.ExpiresAt.Time.Sub(time.Now())))
	if _, err := pipe.Exec(ctx); err != nil {
		return nil, errcode.ErrRedis
	}

	// 5. 返回结果
	return &LoginResponse{
		UID:          u.UID,
		Nickname:     u.Nickname,
		Avatar:       u.Avatar,
		AccessToken:  pair.AccessToken,
		RefreshToken: pair.RefreshToken,
	}, nil
}

// Refresh 用 refresh token 换取新的双 token。
//
// 无感刷新链路：
//   - 前端 API 拦截器检测到 401 → 自动调用 POST /api/user/refresh
//   - 前端拿到新 token → 重试之前失败的请求 → 用户完全无感知
//
// 服务端逻辑：
//  1. 解析 refresh JWT（验证签名 + 有效期）
//  2. 检查 Redis 白名单（refresh:{uid}:{jti} 必须存在）
//  3. 删除旧的 access + refresh token（一次性使用，防重放）
//  4. 签发新的双 token，存入 Redis
//  5. 返回新的 token 对
//
// 如果 refresh token 也过期或被吊销 → 返回 401，前端跳转登录页。
func (us *UserService) Refresh(ctx context.Context, refreshTokenStr string) (*LoginResponse, error) {
	// 1. 解析 refresh token
	claims, err := jwt.ParseRefreshToken(refreshTokenStr)
	if err != nil {
		return nil, errcode.ErrTokenExpired
	}

	// 2. 检查 Redis 白名单
	refreshKey := fmt.Sprintf("refresh:%s:%s", claims.UID, claims.JTI)
	exists, err := redis.Client.Exists(ctx, refreshKey).Result()
	if err != nil {
		return nil, errcode.ErrRedis
	}
	if exists == 0 {
		// refresh token 已被吊销 → 需要重新登录
		return nil, errcode.ErrTokenBlacklisted
	}

	// 3. 删除旧的 token（防止 refresh token 被重放攻击）
	//    旧 access token 可能已过期，删除是安全的（Key 不存在时 DEL 返回 0，无副作用）
	pipe := redis.Client.Pipeline()
	pipe.Del(ctx, refreshKey) // 删除旧 refresh
	// 旧 access token key：我们不知道旧 access token 的 jti（它已经过期了，不在 Redis 中）
	// 所以只删除 refresh 即可。旧 access 要么已过期，要么已被中间件拦截。

	// 4. 签发新的双 token
	pair, accessClaims, refreshClaims, err := jwt.CreateTokenPair(claims.UID, claims.Phone)
	if err != nil {
		return nil, errcode.ErrInternal
	}

	// 5. 存入 Redis
	pipe.Set(ctx, fmt.Sprintf("access:%s:%s", claims.UID, accessClaims.JTI), "1",
		time.Duration(accessClaims.ExpiresAt.Time.Sub(time.Now())))
	pipe.Set(ctx, fmt.Sprintf("refresh:%s:%s", claims.UID, refreshClaims.JTI), "1",
		time.Duration(refreshClaims.ExpiresAt.Time.Sub(time.Now())))
	if _, err := pipe.Exec(ctx); err != nil {
		return nil, errcode.ErrRedis
	}

	// 6. 查用户信息返回（前端需要最新的用户资料）
	u, err := us.userRepo.QueryUserByUID(ctx, claims.UID)
	if err != nil {
		// 用户信息查询失败不影响 token 刷新，返回基本信息即可
		return &LoginResponse{
			UID:          claims.UID,
			AccessToken:  pair.AccessToken,
			RefreshToken: pair.RefreshToken,
		}, nil
	}

	return &LoginResponse{
		UID:          u.UID,
		Nickname:     u.Nickname,
		Avatar:       u.Avatar,
		AccessToken:  pair.AccessToken,
		RefreshToken: pair.RefreshToken,
	}, nil
}

// Logout 登出，从 Redis 删除当前会话的 access + refresh token。
//
// 参数：
//   - uid：当前登录用户的小红书号（从 Auth 中间件的 claims 中获取）
//   - accessJTI：当前 access token 的 jti（同上）
//   - refreshTokenStr：客户端传来的 refresh token（用于定位 Redis key）
//
// 登出后：
//   - 当前 access token 立即失效（Redis 中已删除）
//   - 当前 refresh token 立即失效
//   - 未使用过的 refresh token 也失效（防重放）
//
// 如果需要"所有设备登出"，可删除 refresh:{uid}:* 下所有 key。
func (us *UserService) Logout(ctx context.Context, uid, accessJTI, refreshTokenStr string) error {
	// 1. 删除当前 access token
	accessKey := fmt.Sprintf("access:%s:%s", uid, accessJTI)
	redis.Client.Del(ctx, accessKey)

	// 2. 如果客户端传了 refresh token，解析并删除
	if refreshTokenStr != "" {
		refreshClaims, err := jwt.ParseRefreshToken(refreshTokenStr)
		if err == nil {
			refreshKey := fmt.Sprintf("refresh:%s:%s", refreshClaims.UID, refreshClaims.JTI)
			redis.Client.Del(ctx, refreshKey)
		}
		// 解析失败不阻断登出流程（refresh token 可能已过期）
	}

	return nil
}
