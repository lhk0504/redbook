# RedBook API 接口文档

> **Base URL**: `http://localhost:8080`
>
> **认证方式**: Bearer Token（JWT）
>
> **响应格式**: 所有接口统一返回 `{ "code": 0, "message": "ok", "data": ... }`

---

## 通用说明

### 认证

需要登录的接口在 Header 中携带：

```
Authorization: Bearer <access_token>
```

Token 有效期：access_token 30 分钟，refresh_token 7 天。过期后调用刷新接口获取新 token。

### 错误码

| code | 含义 |
|------|------|
| 0 | 成功 |
| 10001 | 参数错误 |
| 10101 | 未认证 |
| 10102 | Token 过期 |
| 10103 | Token 无效 |
| 10104 | Token 已被吊销 |
| 10201 | 用户不存在 |
| 10202 | 手机号已注册 |
| 10203 | 密码错误 |
| 10207 | 笔记不存在 |
| 10214 | 已关注 |
| 10215 | 未关注 |
| 10216 | 不能关注自己 |
| 10220 | 已拉黑 |
| 10221 | 未拉黑 |
| 10222 | 不能拉黑自己 |
| 10225 | 用户已存在 |
| 10301 | 服务器内部错误 |
| 10302 | 数据库错误 |
| 10303 | Redis 错误 |
| 10305 | 文件过大 |
| 10306 | 文件类型不支持 |
| 10307 | 上传失败 |
| 10401 | 请求过于频繁 |

### 分页

**游标分页**（Feed、关注列表、粉丝列表）：

```
GET /api/xxx?cursor=0&limit=20
```

响应：
```json
{
  "code": 0,
  "data": {
    "list": [...],
    "next_cursor": 1717036800000000,
    "has_more": true
  }
}
```

- `cursor=0` 首页
- 后续页传 `next_cursor` 的值作为 `cursor`

---

## 一、用户模块

### 1.1 注册

```
POST /api/user/register
```

**请求体：**

| 字段 | 类型 | 必填 | 说明 |
|------|------|------|------|
| phone | string | 是 | 手机号，11 位 |
| password | string | 是 | 密码，至少 6 位 |

**请求示例：**
```json
{
  "phone": "13800138000",
  "password": "123456"
}
```

**响应：**
```json
{
  "code": 0,
  "message": "ok"
}
```

**错误码：**
- 10001：参数格式错误
- 10202：手机号已注册

---

### 1.2 登录

```
POST /api/user/login
```

**请求体：**

| 字段 | 类型 | 必填 | 说明 |
|------|------|------|------|
| phone | string | 是 | 手机号 |
| password | string | 是 | 密码 |

**请求示例：**
```json
{
  "phone": "13800138000",
  "password": "123456"
}
```

**响应：**
```json
{
  "code": 0,
  "message": "ok",
  "data": {
    "uid": "319310871752871936",
    "nickname": "",
    "avatar": "",
    "access_token": "eyJhbGciOiJIUzI1NiIs...",
    "refresh_token": "eyJhbGciOiJIUzI1NiIs..."
  }
}
```

**错误码：**
- 10201：用户不存在
- 10203：密码错误
- 10223：账号已被禁用

---

### 1.3 刷新 Token

```
POST /api/user/refresh
```

**请求体：**

| 字段 | 类型 | 必填 | 说明 |
|------|------|------|------|
| refresh_token | string | 是 | 登录时返回的 refresh_token |

**请求示例：**
```json
{
  "refresh_token": "eyJhbGciOiJIUzI1NiIs..."
}
```

**响应：** 同登录响应，返回新的 access_token + refresh_token。

---

### 1.4 登出

```
POST /api/user/logout
```

**需要登录** ✅

**请求体（可选）：**

| 字段 | 类型 | 必填 | 说明 |
|------|------|------|------|
| refresh_token | string | 否 | 传入可同时吊销 refresh_token |

**响应：**
```json
{
  "code": 0,
  "message": "ok"
}
```

---

### 1.5 获取用户主页

```
GET /api/user/:uid
```

**路径参数：**

| 参数 | 类型 | 说明 |
|------|------|------|
| uid | string | 用户小红书号（Snowflake ID 字符串） |

**响应：**
```json
{
  "code": 0,
  "message": "ok",
  "data": {
    "uid": "319310871752871936",
    "nickname": "张三",
    "avatar": "/uploads/2026/05/30/avatar.jpg",
    "gender": 1,
    "bio": "热爱生活",
    "note_count": 42,
    "follower_count": 128,
    "following_count": 56,
    "liked_count": 1024,
    "collected_count": 256
  }
}
```

**错误码：**
- 10201：用户不存在

---

## 二、笔记模块

### 2.1 发布笔记

```
POST /api/note
```

**需要登录** ✅

**请求体：**

| 字段 | 类型 | 必填 | 说明 |
|------|------|------|------|
| title | string | 否 | 标题，最长 128 字符 |
| content | string | 是 | 正文 |
| images | string[] | 否 | 图片 URL 列表，最多 9 张 |
| tags | string[] | 否 | 标签，如 `["穿搭","美食"]` |
| topic_ids | int64[] | 否 | 话题 ID 列表 |
| city | string | 否 | 城市 |
| longitude | float64 | 否 | 经度 |
| latitude | float64 | 否 | 纬度 |

**请求示例：**
```json
{
  "title": "今天的穿搭",
  "content": "分享一套日常穿搭...",
  "images": ["/uploads/2026/05/31/img1.jpg", "/uploads/2026/05/31/img2.jpg"],
  "tags": ["穿搭", "日常"],
  "city": "上海"
}
```

**响应：**
```json
{
  "code": 0,
  "message": "ok",
  "data": {
    "note_id": 319310987851206656
  }
}
```

**说明：** 发布后状态为 `审核中(1)`，MQ 异步审核通过后变为 `已发布(2)`。

---

### 2.2 保存草稿

```
POST /api/note/draft
```

**需要登录** ✅

**请求体：** 同发布笔记。

**响应：** 同发布笔记。

---

### 2.3 草稿转发布

```
PUT /api/note/:id/publish
```

**需要登录** ✅

**路径参数：**

| 参数 | 类型 | 说明 |
|------|------|------|
| id | int64 | 笔记 ID |

**响应：**
```json
{
  "code": 0,
  "message": "ok"
}
```

**错误码：**
- 10207：笔记不存在或非草稿状态

---

### 2.4 笔记详情

```
GET /api/note/:id
```

**路径参数：**

| 参数 | 类型 | 说明 |
|------|------|------|
| id | int64 | 笔记 ID |

**响应：**
```json
{
  "code": 0,
  "message": "ok",
  "data": {
    "id": 319310987851206656,
    "user_id": 319310871752871936,
    "title": "今天的穿搭",
    "content": "分享一套日常穿搭...",
    "images": ["/uploads/2026/05/31/img1.jpg"],
    "tags": ["穿搭"],
    "type": 1,
    "city": "上海",
    "created_at": "2026-05-31T11:07:52+08:00",
    "author_uid": "319310871752871936",
    "author_nickname": "张三",
    "author_avatar": "/uploads/2026/05/30/avatar.jpg",
    "like_count": 128,
    "collect_count": 56,
    "comment_count": 23,
    "view_count": 1024
  }
}
```

**错误码：**
- 10207：笔记不存在

---

### 2.5 用户笔记列表

```
GET /api/user/:uid/notes?cursor=0&limit=10
```

**路径参数：**

| 参数 | 类型 | 说明 |
|------|------|------|
| uid | string | 用户小红书号 |

**查询参数：**

| 参数 | 类型 | 默认值 | 说明 |
|------|------|--------|------|
| cursor | int64 | 0 | 游标，首页传 0 |
| limit | int | 10 | 每页数量，最大 50 |

**响应：** 游标分页格式。

---

## 三、点赞模块

### 3.1 点赞/取消点赞

```
POST /api/like
```

**需要登录** ✅

**请求体：**

| 字段 | 类型 | 必填 | 说明 |
|------|------|------|------|
| note_id | int64 | 是 | 笔记 ID |
| action | int8 | 是 | 1=点赞，2=取消点赞 |

**请求示例：**
```json
{
  "note_id": 319310987851206656,
  "action": 1
}
```

**响应：**
```json
{
  "code": 0,
  "message": "ok",
  "data": {
    "note_id": 319310987851206656,
    "action": 1,
    "like_count": 129
  }
}
```

---

### 3.2 查询是否已点赞

```
POST /api/like/status
```

**需要登录** ✅

**请求体：**

| 字段 | 类型 | 必填 | 说明 |
|------|------|------|------|
| note_id | int64 | 是 | 笔记 ID |

**响应：**
```json
{
  "code": 0,
  "message": "ok",
  "data": {
    "note_id": 319310987851206656,
    "liked": true
  }
}
```

---

## 四、社交模块

### 4.1 关注/取关

```
POST /api/user/:uid/follow
```

**需要登录** ✅

**路径参数：**

| 参数 | 类型 | 说明 |
|------|------|------|
| uid | string | 目标用户小红书号 |

**请求体：**

| 字段 | 类型 | 必填 | 说明 |
|------|------|------|------|
| action | int8 | 是 | 1=关注，2=取关 |

**请求示例：**
```json
{
  "action": 1
}
```

**响应：**
```json
{
  "code": 0,
  "message": "ok",
  "data": {
    "target_id": 319310871752871936,
    "action": 1
  }
}
```

**错误码：**
- 10201：目标用户不存在
- 10216：不能关注自己

---

### 4.2 查询关注状态

```
GET /api/user/:uid/follow/status
```

**需要登录** ✅

**路径参数：**

| 参数 | 类型 | 说明 |
|------|------|------|
| uid | string | 目标用户小红书号 |

**响应：**
```json
{
  "code": 0,
  "message": "ok",
  "data": {
    "target_user_id": 319310871752871936,
    "is_following": true,
    "is_followed_by": false,
    "is_mutual": false
  }
}
```

---

### 4.3 关注列表

```
GET /api/user/:uid/following?cursor=0&limit=20
```

**需要登录** ✅

**路径参数：**

| 参数 | 类型 | 说明 |
|------|------|------|
| uid | string | 用户小红书号 |

**查询参数：**

| 参数 | 类型 | 默认值 | 说明 |
|------|------|--------|------|
| cursor | int64 | 0 | 游标 |
| limit | int | 20 | 每页数量，最大 50 |

**响应：** 游标分页格式，list 中每项结构：

```json
{
  "code": 0,
  "message": "ok",
  "data": {
    "list": [
      {
        "user_id": 319310871752871936,
        "uid": "319310871752871936",
        "nickname": "张三",
        "avatar": "/uploads/2026/05/30/avatar.jpg",
        "bio": "热爱生活"
      }
    ],
    "next_cursor": 319310871752871936,
    "has_more": true
  }
}
```

---

### 4.4 粉丝列表

```
GET /api/user/:uid/followers?cursor=0&limit=20
```

**需要登录** ✅

参数和响应格式同关注列表。

---

### 4.5 拉黑/解除拉黑

```
POST /api/user/:uid/block
```

**需要登录** ✅

**路径参数：**

| 参数 | 类型 | 说明 |
|------|------|------|
| uid | string | 目标用户小红书号 |

**请求体：**

| 字段 | 类型 | 必填 | 说明 |
|------|------|------|------|
| action | int8 | 是 | 1=拉黑，2=解除 |

**响应：**
```json
{
  "code": 0,
  "message": "ok",
  "data": {
    "target_id": 319310871752871936,
    "action": 1
  }
}
```

**错误码：**
- 10220：已拉黑
- 10221：未拉黑
- 10222：不能拉黑自己

---

## 五、上传模块

### 5.1 上传图片

```
POST /api/upload/image
Content-Type: multipart/form-data
```

**需要登录** ✅

**请求参数：**

| 字段 | 类型 | 必填 | 说明 |
|------|------|------|------|
| file | file | 是 | 图片文件 |

**限制：**
- 最大 10MB
- 支持格式：jpg / jpeg / png / webp

**响应：**
```json
{
  "code": 0,
  "message": "ok",
  "data": {
    "url": "/uploads/2026/05/31/319310961913630720.png"
  }
}
```

**图片访问：** 拼接 Base URL，如 `http://localhost:8080/uploads/2026/05/31/319310961913630720.png`

**错误码：**
- 10305：文件过大（超过 10MB）
- 10306：文件类型不支持
- 10307：上传失败

---

## 六、Feed 模块

### 6.1 发现页

```
GET /api/feed/discover?cursor=0&limit=20
```

**查询参数：**

| 参数 | 类型 | 默认值 | 说明 |
|------|------|--------|------|
| cursor | int64 | 0 | 游标（时间戳），首页传 0 |
| limit | int | 20 | 每页数量，最大 50 |

**响应：** 游标分页格式，list 中每项结构：

```json
{
  "code": 0,
  "message": "ok",
  "data": {
    "list": [
      {
        "id": 319310987851206656,
        "user_id": 319310871752871936,
        "title": "今天的穿搭",
        "content": "分享一套日常穿搭...",
        "images": ["/uploads/2026/05/31/img1.jpg"],
        "city": "上海",
        "created_at": "2026-05-31T11:07:52+08:00"
      }
    ],
    "next_cursor": 1717115272000000,
    "has_more": true
  }
}
```

**说明：** 按发布时间倒序，Redis 缓存最新 1000 条，超出部分从 DB 查询。

---

## 七、错误响应格式

所有错误统一返回：

```json
{
  "code": 10201,
  "message": "user not found"
}
```

HTTP 状态码与错误码对应关系见错误码表。
