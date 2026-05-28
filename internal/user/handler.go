package user

import (
	"redbook/internal/pkg/errcode"
	"redbook/internal/pkg/response"
	"redbook/internal/pkg/snowflake"

	"github.com/gin-gonic/gin"
)

type UserHandler struct {
	userService *UserService
}

func NewUserHandler(userService *UserService) *UserHandler {
	return &UserHandler{
		userService: userService,
	}
}

func (h *UserHandler) CreateUser(c *gin.Context) {
	var req CreateUserRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.ErrorWithMsg(c, errcode.ErrInvalidParam, err.Error())
		return
	}

	u := &User{
		ID:       snowflake.GenID(),
		Phone:    req.Phone,
		Password: req.Password,
	}

	if err := h.userService.CreateUser(c, u); err != nil {
		if e, ok := err.(*errcode.Error); ok {
			response.Error(c, e)
		} else {
			response.Error(c, errcode.ErrInternal)
		}
		return
	}

	response.Success(c, gin.H{"message": "user created"})
}
