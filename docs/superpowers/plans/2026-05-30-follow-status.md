# 查询关注状态接口 Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** 实现 `GET /api/user/:uid/follow/status` 接口，查询当前登录用户与目标用户之间的关注状态（是否关注、是否被关注、是否互关）。

**Architecture:** Handler 从 URL 解析目标用户 UID，转换为 user ID 后调用 Service。Service 查询 t_follow 表两次（A→B 和 B→A），组装 FollowStatusResponse 返回。后续可扩展为 Redis Set 缓存查询。

**Tech Stack:** Gin, GORM, MySQL (t_follow 表)

---

## File Map

| 文件 | 操作 | 职责 |
|------|------|------|
| `internal/social/repo.go` | Modify | 新增 `QueryFollow` 方法 |
| `internal/social/service.go` | Modify | 新增 `GetFollowStatus` 方法 |
| `internal/social/handler.go` | Modify | 新增 `GetFollowStatus` handler |
| `internal/http/router.go` | Modify | 注册路由 `GET /api/user/:uid/follow/status` |
| `internal/pkg/errcode/errcode.go` | Modify | 新增 `ErrUserNotFound`（如果不存在） |

---

### Task 1: Repo 层 — 新增 QueryFollow 方法

**Files:**
- Modify: `internal/social/repo.go`

- [ ] **Step 1: 在 repo.go 中新增 QueryFollow 方法**

```go
// QueryFollow 查询关注记录。
// 返回 nil, nil 表示不存在（不视为错误）。
func (r *SocialRepository) QueryFollow(ctx context.Context, userID, followedID int64) (*Follow, error) {
	var follow Follow
	err := r.db.WithContext(ctx).
		Where("user_id = ? AND followed_id = ? AND is_deleted = 0", userID, followedID).
		First(&follow).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &follow, nil
}
```

需要在 repo.go 的 import 中添加 `"context"` 和 `"errors"`。

- [ ] **Step 2: 编译验证**

Run: `go build ./internal/social/...`
Expected: 无报错

---

### Task 2: Service 层 — 新增 GetFollowStatus 方法

**Files:**
- Modify: `internal/social/service.go`

- [ ] **Step 1: 在 service.go 中新增 GetFollowStatus 方法**

```go
import (
	"context"

	"redbook/internal/pkg/errcode"

	"github.com/gin-gonic/gin"
)

// GetFollowStatus 查询当前用户与目标用户之间的关注状态。
func (s *SocialService) GetFollowStatus(ctx *gin.Context, myUserID, targetUserID int64) (*FollowStatusResponse, error) {
	if myUserID == targetUserID {
		return nil, errcode.ErrCannotFollowSelf
	}

	// 查询我是否关注 ta
	myFollow, err := s.repo.QueryFollow(context.Background(), myUserID, targetUserID)
	if err != nil {
		return nil, errcode.ErrDB
	}

	// 查询 ta 是否关注我
	otherFollow, err := s.repo.QueryFollow(context.Background(), targetUserID, myUserID)
	if err != nil {
		return nil, errcode.ErrDB
	}

	isFollowing := myFollow != nil
	isFollowedBy := otherFollow != nil

	return &FollowStatusResponse{
		TargetUserID: targetUserID,
		IsFollowing:  isFollowing,
		IsFollowedBy: isFollowedBy,
		IsMutual:     isFollowing && isFollowedBy,
	}, nil
}
```

需要在 service.go 的 import 中添加 `"context"` 和 `"redbook/internal/pkg/errcode"`。

- [ ] **Step 2: 编译验证**

Run: `go build ./internal/social/...`
Expected: 无报错

---

### Task 3: Handler 层 — 新增 GetFollowStatus

**Files:**
- Modify: `internal/social/handler.go`

- [ ] **Step 1: 在 handler.go 中新增 GetFollowStatus 方法**

```go
import (
	"strconv"

	"redbook/internal/middleware"
	"redbook/internal/pkg/errcode"
	"redbook/internal/pkg/response"

	"github.com/gin-gonic/gin"
)

// GetFollowStatus 查询关注状态。
//
//	GET /api/user/:uid/follow/status
//	Header: Authorization: Bearer <access_token>
func (h *SocialHandler) GetFollowStatus(c *gin.Context) {
	claims := middleware.GetClaims(c)
	if claims == nil {
		response.Error(c, errcode.ErrUnauthorized)
		return
	}

	targetUID := c.Param("uid")
	targetUserID, err := strconv.ParseInt(targetUID, 10, 64)
	if err != nil {
		response.ErrorWithMsg(c, errcode.ErrInvalidParam, "invalid uid")
		return
	}

	resp, err := h.service.GetFollowStatus(c, claims.UserID, targetUserID)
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
```

- [ ] **Step 2: 编译验证**

Run: `go build ./internal/social/...`
Expected: 无报错

---

### Task 4: 注册路由

**Files:**
- Modify: `internal/http/router.go`

- [ ] **Step 1: 在 router.go 中导入 social 包并注册路由**

在 import 中添加：
```go
"redbook/internal/social"
```

在 SetRouter 函数中，interaction 模块之后添加 social 模块：
```go
// —— social 模块 ————————————————————————————————
socialRepo := social.NewSocialRepository(db)
socialService := social.NewSocialService(db, socialRepo, prod)
socialHandler := social.NewSocialHandler(socialService)

socialAuth := r.Group("/api/user", middleware.Auth())
{
	socialAuth.GET("/:uid/follow/status", socialHandler.GetFollowStatus) // 关注状态
}
```

- [ ] **Step 2: 编译验证**

Run: `go build ./...`
Expected: 无报错

- [ ] **Step 3: 提交**

```bash
git add internal/social/ internal/http/router.go
git commit -m "feat(social): implement get follow status API"
```

---

### Task 5: 手动测试

- [ ] **Step 1: 启动服务，调用接口验证**

1. 启动服务：`go run cmd/server/main.go`
2. 登录获取 token
3. 调用 `GET /api/user/{target_uid}/follow/status`，Header 携带 `Authorization: Bearer <token>`
4. 预期返回：
```json
{
  "code": 0,
  "message": "ok",
  "data": {
    "target_user_id": 123,
    "is_following": false,
    "is_followed_by": false,
    "is_mutual": false
  }
}
```
