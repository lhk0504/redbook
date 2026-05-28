package user

import (
	"context"
	"redbook/internal/pkg/snowflake"
	"strconv"

	"redbook/internal/pkg/errcode"

	"golang.org/x/crypto/bcrypt"
)

type UserService struct {
	userRepo *UserRepository
}

func NewUserService(userRepo *UserRepository) *UserService {
	return &UserService{userRepo: userRepo}
}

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
	user.ID = snowflake.GenID()
	user.UID = strconv.FormatInt(snowflake.GenID(), 10)
	// 3. 写入 MySQL
	if err := us.userRepo.CreateUser(ctx, user); err != nil {
		return errcode.ErrDB
	}
	return nil
}
