# RedBook — 模块功能划分文档

## 模块总览

| 序号 | 模块 | 包名 | 说明 | 状态 |
|------|------|------|------|------|
| 1 | 用户模块 | `user` | 注册、登录、Token 管理 | ✅ 基本完成 |
| 2 | 笔记模块 | `note` | 笔记 CRUD、草稿、详情查询 | ✅ 基本完成 |
| 3 | 互动模块 | `interaction` | 点赞、收藏、评论、转发 | 点赞完成 |
| 4 | 社交模块 | `social` | 关注、粉丝、拉黑 | 待实现 |
| 5 | Feed 模块 | `feed` | 时间线、发现页、同城 | 待实现 |
| 6 | 搜索模块 | `search` | 全文检索、热搜 | 待实现 |
| 7 | 通知模块 | `notification` | 消息推送、未读计数 | 待实现 |
| 8 | 审核模块 | `audit` | 敏感词过滤、举报 | 待实现 |
| 9 | 话题模块 | `topic` | 话题管理 | 待实现 |
| 10 | 上传模块 | `upload` | MinIO 预签名上传 | 待实现 |

---

## 1. 用户模块 `user`

| 功能 | 方法 | 路径 | 认证 | 状态 |
|------|------|------|------|------|
| 注册 | POST | `/api/user/register` | 否 | ✅ |
| 登录 | POST | `/api/user/login` | 否 | ✅ |
| 刷新 Token | POST | `/api/user/refresh` | 否 | ✅ |
| 登出 | POST | `/api/user/logout` | 是 | ✅ |
| 获取自己资料 | GET | `/api/user/me` | 是 | 待实现 |
| 获取他人主页 | GET | `/api/user/:uid` | 否 | 待实现 |
| 编辑资料 | PUT | `/api/user/profile` | 是 | 待实现 |

---

## 2. 笔记模块 `note`

| 功能 | 方法 | 路径 | 认证 | 状态 |
|------|------|------|------|------|
| 发布笔记 | POST | `/api/note` | 是 | ✅ |
| 保存草稿 | POST | `/api/note/draft` | 是 | ✅ |
| 草稿转发布 | PUT | `/api/note/:id/publish` | 是 | ✅ |
| 笔记详情 | GET | `/api/note/:id` | 否 | ✅ |
| 用户笔记列表 | GET | `/api/user/:uid/notes` | 否 | ✅ |
| 编辑笔记 | PUT | `/api/note/:id` | 是 | 待实现 |
| 删除笔记 | DELETE | `/api/note/:id` | 是 | 待实现 |

---

## 3. 互动模块 `interaction`

### 3.1 点赞

| 功能 | 方法 | 路径 | 认证 | 状态 |
|------|------|------|------|------|
| 点赞/取消赞 | POST | `/api/like` | 是 | ✅ |
| 是否已赞 | POST | `/api/like/status` | 是 | ✅ |

### 3.2 收藏

| 功能 | 方法 | 路径 | 认证 | 状态 |
|------|------|------|------|------|
| 收藏/取消收藏 | POST | `/api/collect` | 是 | 待实现 |
| 收藏夹列表 | GET | `/api/collect/folders` | 是 | 待实现 |
| 创建收藏夹 | POST | `/api/collect/folder` | 是 | 待实现 |

### 3.3 评论

| 功能 | 方法 | 路径 | 认证 | 状态 |
|------|------|------|------|------|
| 发表评论 | POST | `/api/comment` | 是 | 待实现 |
| 楼中楼回复 | POST | `/api/comment/:id/reply` | 是 | 待实现 |
| 评论列表 | GET | `/api/note/:id/comments` | 否 | 待实现 |
| 删除评论 | DELETE | `/api/comment/:id` | 是 | 待实现 |

---

## 4. 社交模块 `social`

| 功能 | 方法 | 路径 | 认证 | 状态 |
|------|------|------|------|------|
| 关注 | POST | `/api/user/:uid/follow` | 是 | 待实现 |
| 取关 | DELETE | `/api/user/:uid/follow` | 是 | 待实现 |
| 关注列表 | GET | `/api/user/:uid/following` | 否 | 待实现 |
| 粉丝列表 | GET | `/api/user/:uid/followers` | 否 | 待实现 |
| 互关好友 | GET | `/api/user/friends` | 是 | 待实现 |
| 拉黑 | POST | `/api/user/:uid/block` | 是 | 待实现 |
| 解除拉黑 | DELETE | `/api/user/:uid/block` | 是 | 待实现 |

---

## 5. Feed 模块 `feed`

| 功能 | 方法 | 路径 | 认证 | 状态 |
|------|------|------|------|------|
| 关注 Feed | GET | `/api/feed/following` | 是 | 待实现 |
| 发现 Feed | GET | `/api/feed/discover` | 否 | 待实现 |
| 同城 Feed | GET | `/api/feed/city` | 否 | 待实现 |
| 话题 Feed | GET | `/api/feed/topic/:id` | 否 | 待实现 |
| 浏览历史 | GET | `/api/feed/history` | 是 | 待实现 |

---

## 6. 搜索模块 `search`

| 功能 | 方法 | 路径 | 认证 | 状态 |
|------|------|------|------|------|
| 笔记搜索 | GET | `/api/search/note` | 否 | 待实现 |
| 用户搜索 | GET | `/api/search/user` | 否 | 待实现 |
| 话题搜索 | GET | `/api/search/topic` | 否 | 待实现 |
| 搜索建议 | GET | `/api/search/suggest` | 否 | 待实现 |
| 热搜榜 | GET | `/api/search/hot` | 否 | 待实现 |

---

## 7. 通知模块 `notification`

| 功能 | 方法 | 路径 | 认证 | 状态 |
|------|------|------|------|------|
| 通知列表 | GET | `/api/notification` | 是 | 待实现 |
| 未读计数 | GET | `/api/notification/unread` | 是 | 待实现 |
| 标记已读 | PUT | `/api/notification/:id/read` | 是 | 待实现 |
| 全部已读 | PUT | `/api/notification/read-all` | 是 | 待实现 |

---

## 8. 审核模块 `audit`

- 敏感词过滤（笔记发布 + 评论发表时触发）
- 图片审核（对接第三方服务）
- 举报处理（管理员接口）

---

## 9. 话题模块 `topic`

| 功能 | 方法 | 路径 | 认证 | 状态 |
|------|------|------|------|------|
| 话题列表 | GET | `/api/topic` | 否 | 待实现 |
| 话题详情 | GET | `/api/topic/:id` | 否 | 待实现 |

---

## 10. 上传模块 `upload`

| 功能 | 方法 | 路径 | 认证 | 状态 |
|------|------|------|------|------|
| 获取预签名 URL | POST | `/api/upload/presign` | 是 | 待实现 |
| 上传完成回调 | POST | `/api/upload/callback` | 是 | 待实现 |
