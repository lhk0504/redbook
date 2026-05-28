package user

import (
	"context"
	"errors"

	"gorm.io/gorm"
)

type UserRepository struct {
	db *gorm.DB
}

func NewUserRepository(db *gorm.DB) *UserRepository {
	return &UserRepository{db: db}
}

// QueryUserByPhone 根据手机号查询用户。
// 如果用户不存在，返回 nil, nil（不视为错误，由上层 service 判断）。
func (ur *UserRepository) QueryUserByPhone(ctx context.Context, phone string) (*User, error) {
	var user User
	err := ur.db.WithContext(ctx).Where("phone = ?", phone).First(&user).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &user, nil
}

// QueryUserByUID 根据小红书号查询用户。
// 如果用户不存在，返回 nil, nil。
func (ur *UserRepository) QueryUserByUID(ctx context.Context, uid string) (*User, error) {
	var user User
	err := ur.db.WithContext(ctx).Where("uid = ?", uid).First(&user).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &user, nil
}

// CreateUser 插入一条用户记录。
func (ur *UserRepository) CreateUser(ctx context.Context, user *User) error {
	return ur.db.WithContext(ctx).Create(user).Error
}
