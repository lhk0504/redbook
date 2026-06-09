package user

import (
	"context"
	"fmt"
	"strconv"
	"time"

	"redbook/internal/pkg/cache"
	"redbook/internal/pkg/errcode"
	"redbook/internal/pkg/jwt"
	iredis "redbook/internal/pkg/redis"

	"golang.org/x/crypto/bcrypt"
	"gorm.io/gorm"
)

type UserService struct {
	db       *gorm.DB
	userRepo *UserRepository
}

func NewUserService(db *gorm.DB, userRepo *UserRepository) *UserService {
	return &UserService{db: db, userRepo: userRepo}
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

	// 3. 使用 Redis INCR 生成用户 ID 和小红书号 UID
	id, err := iredis.Client.Incr(ctx, cache.UserCounterKey()).Result()
	if err != nil {
		return errcode.ErrRedis
	}
	user.ID = id
	user.UID = strconv.FormatInt(id, 10)

	// 4. 写入 MySQL
	if err := us.userRepo.CreateUser(ctx, user); err != nil {
		return errcode.ErrDB
	}

	// 写入用户布隆过滤器
	iredis.Client.Do(ctx, "BF.ADD", iredis.USERISEXISTBLOOM, user.ID)

	return nil
}

// Login 用户登录，返回双 token。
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
	pair, accessClaims, refreshClaims, err := jwt.CreateTokenPair(u.ID, u.UID, u.Phone)
	if err != nil {
		return nil, errcode.ErrInternal
	}

	// 4. 将两个 token 的 jti 存入 Redis 白名单
	pipe := iredis.Client.Pipeline()
	pipe.Set(ctx, cache.AccessKey(u.UID, accessClaims.JTI), "1",
		time.Duration(accessClaims.ExpiresAt.Time.Sub(time.Now())))
	pipe.Set(ctx, cache.RefreshKey(u.UID, refreshClaims.JTI), "1",
		time.Duration(refreshClaims.ExpiresAt.Time.Sub(time.Now())))
	if _, err := pipe.Exec(ctx); err != nil {
		return nil, errcode.ErrRedis
	}

	// 5. 返回结果
	return &LoginResponse{
		ID:           u.ID,
		UID:          u.UID,
		Nickname:     u.Nickname,
		Avatar:       u.Avatar,
		AccessToken:  pair.AccessToken,
		RefreshToken: pair.RefreshToken,
	}, nil
}

// Refresh 用 refresh token 换取新的双 token。
func (us *UserService) Refresh(ctx context.Context, refreshTokenStr string) (*LoginResponse, error) {
	// 1. 解析 refresh token
	claims, err := jwt.ParseRefreshToken(refreshTokenStr)
	if err != nil {
		return nil, errcode.ErrTokenExpired
	}

	// 2. 检查 Redis 白名单
	refreshKey := cache.RefreshKey(claims.UID, claims.JTI)
	exists, err := iredis.Client.Exists(ctx, refreshKey).Result()
	if err != nil {
		return nil, errcode.ErrRedis
	}
	if exists == 0 {
		return nil, errcode.ErrTokenBlacklisted
	}

	// 3. 删除旧的 refresh token（防止重放攻击）
	pipe := iredis.Client.Pipeline()
	pipe.Del(ctx, refreshKey)

	// 4. 签发新的双 token
	pair, accessClaims, refreshClaims, err := jwt.CreateTokenPair(claims.UserID, claims.UID, claims.Phone)
	if err != nil {
		return nil, errcode.ErrInternal
	}

	// 5. 存入 Redis
	pipe.Set(ctx, cache.AccessKey(claims.UID, accessClaims.JTI), "1",
		time.Duration(accessClaims.ExpiresAt.Time.Sub(time.Now())))
	pipe.Set(ctx, cache.RefreshKey(claims.UID, refreshClaims.JTI), "1",
		time.Duration(refreshClaims.ExpiresAt.Time.Sub(time.Now())))
	if _, err := pipe.Exec(ctx); err != nil {
		return nil, errcode.ErrRedis
	}

	// 6. 查用户信息返回
	u, err := us.userRepo.QueryUserByUID(ctx, claims.UID)
	if err != nil {
		return &LoginResponse{
			ID:           claims.UserID,
			UID:          claims.UID,
			AccessToken:  pair.AccessToken,
			RefreshToken: pair.RefreshToken,
		}, nil
	}

	return &LoginResponse{
		ID:           u.ID,
		UID:          u.UID,
		Nickname:     u.Nickname,
		Avatar:       u.Avatar,
		AccessToken:  pair.AccessToken,
		RefreshToken: pair.RefreshToken,
	}, nil
}

// Logout 登出，从 Redis 删除当前会话的 access + refresh token。
func (us *UserService) Logout(ctx context.Context, uid, accessJTI, refreshTokenStr string) error {
	// 1. 删除当前 access token
	iredis.Client.Del(ctx, cache.AccessKey(uid, accessJTI))

	// 2. 如果客户端传了 refresh token，解析并删除
	if refreshTokenStr != "" {
		refreshClaims, err := jwt.ParseRefreshToken(refreshTokenStr)
		if err == nil {
			iredis.Client.Del(ctx, cache.RefreshKey(refreshClaims.UID, refreshClaims.JTI))
		}
	}

	return nil
}

// GetUserByUID 根据小红书号查询用户公开信息。
// 供其他模块（如 note 模块获取作者信息）调用。
// 用户不存在时返回 nil, nil。
func (us *UserService) GetUserByUID(ctx context.Context, uid string) (*UserInfoResponse, error) {
	u, err := us.userRepo.QueryUserByUID(ctx, uid)
	if err != nil {
		return nil, err
	}
	if u == nil {
		return nil, nil
	}
	return &UserInfoResponse{
		ID:       u.ID,
		UID:      u.UID,
		Nickname: u.Nickname,
		Avatar:   u.Avatar,
		Gender:   u.Gender,
		Bio:      u.Bio,
	}, nil
}

// GetUserProfile 根据小红书号查询用户主页信息（含计数）。
// GetUserProfile 查询用户主页信息。
// viewerID: 当前登录用户 ID（0 表示未登录），用于查询关注状态。
func (us *UserService) GetUserProfile(ctx context.Context, userID int64, viewerID int64) (*UserProfileResponse, error) {
	// 1. 查用户信息
	u, err := us.userRepo.QueryUserByID(ctx, userID)
	if err != nil {
		return nil, errcode.ErrDB
	}
	if u == nil {
		return nil, errcode.ErrUserNotFound
	}

	// 2. 查用户计数
	var uc UserCount
	us.db.WithContext(ctx).Where("user_id = ?", u.ID).First(&uc)

	resp := &UserProfileResponse{
		UID:            u.UID,
		Nickname:       u.Nickname,
		Avatar:         u.Avatar,
		Gender:         u.Gender,
		Bio:            u.Bio,
		NoteCount:      uc.NoteCount,
		FollowerCount:  uc.FollowerCount,
		FollowingCount: uc.FollowingCount,
		LikedCount:     uc.LikedCount,
		CollectedCount: uc.CollectedCount,
	}

	// 3. 查询关注状态（登录用户查看他人主页时）
	if viewerID > 0 && viewerID != userID {
		isFollowing := us.isFollowing(ctx, viewerID, userID)
		isFollowedBy := us.isFollowing(ctx, userID, viewerID)
		resp.IsFollowing = isFollowing
		resp.IsFollowedBy = isFollowedBy
		resp.IsMutual = isFollowing && isFollowedBy
	}

	return resp, nil
}

// isFollowing 判断 A 是否关注了 B（Redis 优先 + DB 回源）。
func (us *UserService) isFollowing(ctx context.Context, userID, targetID int64) bool {
	// Redis 快速路径
	key := fmt.Sprintf("user:following:%d", userID)
	score, err := iredis.Client.ZScore(ctx, key, fmt.Sprintf("%d", targetID)).Result()
	if err == nil && score > 0 {
		return true
	}

	// DB 回源
	var count int64
	us.db.WithContext(ctx).Table("t_follow").
		Where("user_id = ? AND followed_id = ? AND is_deleted = 0", userID, targetID).
		Count(&count)
	return count > 0
}

// EditProfile 编辑用户资料。
func (us *UserService) EditProfile(ctx context.Context, userID int64, req *EditProfileRequest) error {
	updates := make(map[string]interface{})

	if req.Nickname != "" {
		updates["nickname"] = req.Nickname
	}
	if req.Avatar != "" {
		updates["avatar"] = req.Avatar
	}
	if req.Gender != nil {
		updates["gender"] = *req.Gender
	}
	if req.Birthday != "" {
		updates["birthday"] = req.Birthday
	}
	if req.Bio != "" {
		updates["bio"] = req.Bio
	}

	if len(updates) == 0 {
		return nil
	}

	if err := us.userRepo.UpdateUserProfile(ctx, userID, updates); err != nil {
		return errcode.ErrDB
	}

	// 更新 Redis 缓存中的用户信息
	us.updateUserCache(ctx, userID)

	return nil
}

// updateUserCache 异步更新 Redis 中的用户信息缓存。
func (us *UserService) updateUserCache(ctx context.Context, userID int64) {
	u, err := us.userRepo.QueryUserByID(ctx, userID)
	if err != nil || u == nil {
		return
	}
	warmUserCache(ctx, &UserInfoResponse{
		ID:       u.ID,
		UID:      u.UID,
		Nickname: u.Nickname,
		Avatar:   u.Avatar,
		Gender:   u.Gender,
		Bio:      u.Bio,
	})
}

// GetUserByID 根据用户 ID 查询用户公开信息。
// 三级策略：Redis Cache → MySQL → 异步回填缓存。
// 供其他模块（如 note 模块获取作者信息）调用。
// 用户不存在时返回 nil, nil。
func (us *UserService) GetUserByID(ctx context.Context, id int64) (*UserInfoResponse, error) {
	// 1. 查缓存
	cached, err := iredis.Client.HGetAll(ctx, cache.UserKey(id)).Result()
	if err == nil && len(cached) > 0 {
		return parseUserCache(cached, id), nil
	}

	// 2. 回源 MySQL
	u, err := us.userRepo.QueryUserByID(ctx, id)
	if err != nil {
		return nil, err
	}
	if u == nil {
		return nil, nil
	}

	resp := &UserInfoResponse{
		ID:       u.ID,
		UID:      u.UID,
		Nickname: u.Nickname,
		Avatar:   u.Avatar,
		Gender:   u.Gender,
		Bio:      u.Bio,
	}

	// 3. 异步回填缓存
	go func() {
		warmUserCache(context.Background(), resp)
	}()

	return resp, nil
}

// GetUsersByIDs 根据用户 ID 列表批量查询用户公开信息。
// Pipeline 批量查缓存，缺失部分回源 MySQL 并异步回填。
// 供其他模块（如 note 模块批量获取作者信息）调用。
func (us *UserService) GetUsersByIDs(ctx context.Context, ids []int64) ([]*UserInfoResponse, error) {
	if len(ids) == 0 {
		return nil, nil
	}

	// 1. 批量查缓存
	type cacheResult struct {
		data map[string]string
		err  error
	}
	cacheResults := make([]cacheResult, len(ids))
	for i, id := range ids {
		data, err := iredis.Client.HGetAll(ctx, cache.UserKey(id)).Result()
		cacheResults[i] = cacheResult{data: data, err: err}
	}

	// 2. 分离命中和未命中
	results := make([]*UserInfoResponse, 0, len(ids))
	missedIDs := make([]int64, 0)

	for i, cr := range cacheResults {
		if cr.err == nil && len(cr.data) > 0 {
			results = append(results, parseUserCache(cr.data, ids[i]))
		} else {
			missedIDs = append(missedIDs, ids[i])
		}
	}

	// 3. 缺失部分回源 MySQL
	if len(missedIDs) > 0 {
		users, err := us.userRepo.QueryUsersByIDs(ctx, missedIDs)
		if err != nil {
			return results, nil // 降级：返回已有的缓存结果
		}

		for _, u := range users {
			resp := &UserInfoResponse{
				ID:       u.ID,
				UID:      u.UID,
				Nickname: u.Nickname,
				Avatar:   u.Avatar,
				Gender:   u.Gender,
				Bio:      u.Bio,
			}
			results = append(results, resp)
		}

		// 4. 异步回填缓存
		go func() {
			for _, u := range users {
				warmUserCache(context.Background(), &UserInfoResponse{
					ID:       u.ID,
					UID:      u.UID,
					Nickname: u.Nickname,
					Avatar:   u.Avatar,
				})
			}
		}()
	}

	return results, nil
}

// warmUserCache 将用户信息写入 Redis Hash 缓存，TTL = 24h。
func warmUserCache(ctx context.Context, resp *UserInfoResponse) {
	key := cache.UserKey(resp.ID)
	iredis.Client.HSet(ctx, key, map[string]interface{}{
		"id":       resp.ID,
		"uid":      resp.UID,
		"nickname": resp.Nickname,
		"avatar":   resp.Avatar,
	})
	iredis.Client.Expire(ctx, key, cache.UserTTL)
}

// parseUserCache 将 Redis Hash 数据解析为 UserInfoResponse。
func parseUserCache(data map[string]string, id int64) *UserInfoResponse {
	return &UserInfoResponse{
		ID:       id,
		UID:      data["uid"],
		Nickname: data["nickname"],
		Avatar:   data["avatar"],
	}
}
