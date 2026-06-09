package user

import (
	"strconv"

	"redbook/internal/middleware"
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

// CreateUser 用户注册。
//
//	POST /api/user/register
//	Body: { "phone": "13800138000", "password": "123456" }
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

	response.Success(c, nil)
}

// Login 用户登录。
//
//	POST /api/user/login
//	Body: { "phone": "13800138000", "password": "123456" }
//
//	响应中包含 access_token 和 refresh_token，
//	后续请求在 Header 中携带 Authorization: Bearer <access_token>。
func (h *UserHandler) Login(c *gin.Context) {
	var req LoginRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.ErrorWithMsg(c, errcode.ErrInvalidParam, err.Error())
		return
	}

	resp, err := h.userService.Login(c, req.Phone, req.Password)
	if err != nil {
		if e, ok := err.(*errcode.Error); ok {
			response.Error(c, e)
		} else {
			response.Error(c, errcode.ErrInternal)
		}
		return
	}

	response.Success(c, resp)
}

// Refresh 无感刷新 token。
//
//	POST /api/user/refresh
//	Body: { "refresh_token": "eyJ..." }
//
// 前端调用时机：
//   - 任何 API 返回 401（access token 过期）时
//   - 前端拦截器自动调用此接口，获取新 token 后重试原请求
//   - 整个过程用户完全无感知
//
// 前端伪代码：
//
//	axios.interceptors.response.use(
//	  response => response,
//	  async error => {
//	    if (error.response.status === 401) {
//	      const { data } = await refreshToken();
//	      error.config.headers.Authorization = `Bearer ${data.access_token}`;
//	      return axios(error.config); // 重试原请求
//	    }
//	    return Promise.reject(error);
//	  }
//	);
func (h *UserHandler) Refresh(c *gin.Context) {
	var req RefreshRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.ErrorWithMsg(c, errcode.ErrInvalidParam, err.Error())
		return
	}

	resp, err := h.userService.Refresh(c, req.RefreshToken)
	if err != nil {
		if e, ok := err.(*errcode.Error); ok {
			response.Error(c, e)
		} else {
			response.Error(c, errcode.ErrInternal)
		}
		return
	}

	response.Success(c, resp)
}

// Logout 登出，立即使当前 token 失效。
//
//	POST /api/user/logout
//	Header: Authorization: Bearer <access_token>
//	Body: { "refresh_token": "eyJ..." }  （可选，用于吊销 refresh token）
//
// 登出后：
//   - 当前 access token 立即失效（Redis 白名单中删除）
//   - 如果传了 refresh token，也会被吊销
//   - 未传 refresh token 时，refresh token 会在自然过期后失效
func (h *UserHandler) Logout(c *gin.Context) {
	// 从 Auth 中间件注入的 claims 中获取 uid + accessJTI
	claims := middleware.GetClaims(c)
	if claims == nil {
		response.Error(c, errcode.ErrUnauthorized)
		return
	}

	// 可选：客户端可在 body 中传 refresh token 一并吊销
	var refreshToken string
	var req struct {
		RefreshToken string `json:"refresh_token"`
	}
	if err := c.ShouldBindJSON(&req); err == nil {
		refreshToken = req.RefreshToken
	}

	if err := h.userService.Logout(c, claims.UID, claims.JTI, refreshToken); err != nil {
		response.Error(c, errcode.ErrInternal)
		return
	}

	response.Success(c, nil)
}

// EditProfile 编辑个人资料。
//
//	PUT /api/user/profile
//	Header: Authorization: Bearer <access_token>
func (h *UserHandler) EditProfile(c *gin.Context) {
	claims := middleware.GetClaims(c)
	if claims == nil {
		response.Error(c, errcode.ErrUnauthorized)
		return
	}

	var req EditProfileRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.ErrorWithMsg(c, errcode.ErrInvalidParam, err.Error())
		return
	}

	if err := h.userService.EditProfile(c, claims.UserID, &req); err != nil {
		if e, ok := err.(*errcode.Error); ok {
			response.Error(c, e)
		} else {
			response.Error(c, errcode.ErrInternal)
		}
		return
	}

	response.Success(c, nil)
}

// GetUserProfile 获取用户主页（公开接口）。
//
//	GET /api/user/:id
func (h *UserHandler) GetUserProfile(c *gin.Context) {
	userID, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		response.ErrorWithMsg(c, errcode.ErrInvalidParam, "invalid user id")
		return
	}

	// 获取当前登录用户 ID（可选，未登录时为 0）
	var viewerID int64
	if claims := middleware.GetClaims(c); claims != nil {
		viewerID = claims.UserID
	}

	resp, err := h.userService.GetUserProfile(c, userID, viewerID)
	if err != nil {
		if e, ok := err.(*errcode.Error); ok {
			response.Error(c, e)
		} else {
			response.Error(c, errcode.ErrInternal)
		}
		return
	}

	response.Success(c, resp)
}
