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

// CreateUser 在同一事务中插入用户记录和用户计数记录。
func (ur *UserRepository) CreateUser(ctx context.Context, user *User) error {
	return ur.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		// 1. 插入用户
		if err := tx.Create(user).Error; err != nil {
			return err
		}
		// 2. 插入用户计数（所有计数为 0）
		return tx.Create(&UserCount{UserID: user.ID}).Error
	})
}

// QueryUserByID 根据用户 ID 查询用户。
// 如果用户不存在，返回 nil, nil。
func (ur *UserRepository) QueryUserByID(ctx context.Context, id int64) (*User, error) {
	var user User
	err := ur.db.WithContext(ctx).Where("id = ?", id).First(&user).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &user, nil
}

// UpdateUserProfile 更新用户资料（只更新非零值字段）。
func (ur *UserRepository) UpdateUserProfile(ctx context.Context, userID int64, updates map[string]interface{}) error {
	return ur.db.WithContext(ctx).Model(&User{}).Where("id = ?", userID).Updates(updates).Error
}

// QueryUsersByIDs 根据用户 ID 列表批量查询用户。
func (ur *UserRepository) QueryUsersByIDs(ctx context.Context, ids []int64) ([]User, error) {
	var users []User
	if err := ur.db.WithContext(ctx).Where("id IN ?", ids).Find(&users).Error; err != nil {
		return nil, err
	}
	return users, nil
}
