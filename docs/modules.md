# RedBook — 模块功能划分文档

## 一、模块总览

| 序号 | 模块 | 包名 | 说明 |
|------|------|------|------|
| 1 | 用户模块 | `user` | 注册、登录、认证、个人资料 |
| 2 | 笔记模块 | `note` | 笔记 CRUD、草稿、定时发布 |
| 3 | 互动模块 | `interaction` | 点赞、收藏、评论、转发 |
| 4 | 社交模块 | `social` | 关注、粉丝、拉黑 |
| 5 | Feed 模块 | `feed` | 时间线、发现页、同城、话题聚合 |
| 6 | 搜索模块 | `search` | 全文检索、搜索建议、热搜 |
| 7 | 通知模块 | `notification` | 消息推送、未读计数、WebSocket |
| 8 | 审核模块 | `audit` | 敏感词过滤、举报 |
| 9 | 话题模块 | `topic` | 话题管理 |
| 10 | 上传模块 | `upload` | MinIO 预签名上传 |
| 11 | MQ 消费者 | `mq` | 异步任务（Fan-out、计数、搜索同步、通知） |
| 12 | 公共基础设施 | `middleware/pkg` | 认证、限流、ID 生成、日志、配置 |

---

## 二、各模块详细功能

### 2.1 用户模块 `user`

| 功能 | 方法 | 路径 | 认证 |
|------|------|------|------|
| 发送短信验证码 | `POST` | `/api/user/sms` | 否 |
| 手机号 + 验证码注册 | `POST` | `/api/user/register` | 否 |
| 密码登录 | `POST` | `/api/user/login` | 否 |
| 刷新 Token | `POST` | `/api/user/refresh` | 否（refresh token） |
| 主动登出 | `POST` | `/api/user/logout` | 是 |
| 获取自己的资料 | `GET` | `/api/user/me` | 是 |
| 获取他人主页 | `GET` | `/api/user/:uid` | 否 |
| 编辑个人资料 | `PUT` | `/api/user/profile` | 是 |

**要点：**

- 注册 / 登录返回 access token（短期，30min）+ refresh token（长期，7d）
- 登出时将 JWT 的 `jti` 加入 Redis 黑名单，到期时间与 token 剩余有效期一致
- 短信验证码限制：同手机号 60 秒内只能发一次，验证码 5 分钟过期
- 密码使用 bcrypt 加密存储

---

### 2.2 笔记模块 `note`

| 功能 | 方法 | 路径 | 认证 |
|------|------|------|------|
| 发布笔记 | `POST` | `/api/note` | 是 |
| 编辑笔记 | `PUT` | `/api/note/:id` | 是（作者） |
| 删除笔记 | `DELETE` | `/api/note/:id` | 是（作者） |
| 笔记详情 | `GET` | `/api/note/:id` | 否 |
| 用户笔记列表 | `GET` | `/api/user/:uid/notes` | 否 |
| 保存草稿 | `POST` | `/api/note/draft` | 是 |
| 草稿列表 | `GET` | `/api/note/drafts` | 是 |
| 草稿转发布 | `PUT` | `/api/note/:id/publish` | 是（作者） |

**要点：**

- 笔记支持图文类型（`type=1`），可携带多张图片、标签（文本数组）、话题
- 发布时自动触发敏感词过滤，不通过则状态为 `1审核中`
- 发布成功后：发送 `note_publish` MQ 消息，异步通知 Meilisearch 索引 + 粉丝 Feed 扇出
- 草稿状态为 `status=0`，不触发 MQ
- 删除为软删除（GORM `deleted_at`）

---

### 2.3 互动模块 `interaction`

| 功能 | 方法 | 路径 | 认证 |
|------|------|------|------|
| 点赞 | `POST` | `/api/note/:id/like` | 是 |
| 取消点赞 | `DELETE` | `/api/note/:id/like` | 是 |
| 是否已点赞 | `GET` | `/api/note/:id/liked` | 是 |
| 收藏到收藏夹 | `POST` | `/api/note/:id/collect` | 是 |
| 取消收藏 | `DELETE` | `/api/note/:id/collect` | 是 |
| 创建收藏夹 | `POST` | `/api/collect/folder` | 是 |
| 编辑收藏夹 | `PUT` | `/api/collect/folder/:id` | 是 |
| 删除收藏夹 | `DELETE` | `/api/collect/folder/:id` | 是 |
| 收藏夹列表 | `GET` | `/api/collect/folders` | 是 |
| 收藏夹详情 | `GET` | `/api/collect/folder/:id` | 是（私密仅自己） |
| 发表一级评论 | `POST` | `/api/note/:id/comment` | 是 |
| 楼中楼回复 | `POST` | `/api/comment/:id/reply` | 是 |
| 评论列表 | `GET` | `/api/note/:id/comments` | 否 |
| 删除评论 | `DELETE` | `/api/comment/:id` | 是（作者） |
| 转发笔记 | `POST` | `/api/note/:id/share` | 是 |

**要点：**

- 点赞为幂等操作：重复点赞通过 `uk_user_note` 唯一索引静默忽略
- 取消点赞时删除 `t_like` 记录 + 发 MQ 异步递减计数
- 评论采用楼中楼模式：一级评论 `parent_id=0`，回复某评论时记录 `parent_id`（根评论）和 `reply_to`（目标评论）+ `reply_uid`（目标用户）
- 收藏夹默认公开（`is_public=1`），用户可修改为私密
- 转发仅记录 `share_count` 递增，不创建新笔记副本
- 所有互动操作均发送 `interaction` MQ 消息，由 Count Consumer 异步更新 Redis 计数

---

### 2.4 社交模块 `social`

| 功能 | 方法 | 路径 | 认证 |
|------|------|------|------|
| 关注 | `POST` | `/api/user/:uid/follow` | 是 |
| 取关 | `DELETE` | `/api/user/:uid/follow` | 是 |
| 关注列表 | `GET` | `/api/user/:uid/following` | 否 |
| 粉丝列表 | `GET` | `/api/user/:uid/followers` | 否 |
| 互关好友列表 | `GET` | `/api/user/friends` | 是 |
| 判断关系状态 | `GET` | `/api/user/:uid/relation` | 是 |
| 拉黑 | `POST` | `/api/user/:uid/block` | 是 |
| 解除拉黑 | `DELETE` | `/api/user/:uid/block` | 是 |
| 黑名单列表 | `GET` | `/api/user/blacklist` | 是 |

**要点：**

- 关注 / 取关通过 `uk_user_followed` 唯一索引保证幂等
- 关注成功后发送 `follow_event` MQ 消息，异步更新 `follower_count` / `following_count` + 发送通知
- 拉黑后双方互不可见：对方的笔记不出现在自己的 Feed 中，对方的评论被过滤
- 互关好友列表：取关注列表与粉丝列表的交集
- 判断关系状态接口返回 `{is_following, is_followed, is_blocked, is_blocked_by}` 四个布尔值

---

### 2.5 Feed 模块 `feed`

| 功能 | 方法 | 路径 | 认证 |
|------|------|------|------|
| 关注页 Feed | `GET` | `/api/feed/following` | 是 |
| 发现页 Feed | `GET` | `/api/feed/discover` | 否 |
| 同城 Feed | `GET` | `/api/feed/city` | 否 |
| 话题聚合 Feed | `GET` | `/api/feed/topic/:topic_id` | 否 |
| 浏览历史 | `GET` | `/api/feed/history` | 是 |

**要点：**

- 关注页 Feed 采用推拉结合：
  - 粉丝 < 1000（小 V）：发布时推送到粉丝的 `feed:following:{follower_uid}` ZSet
  - 粉丝 >= 1000（大 V）：不推送，读时从 `feed:author:{author_uid}` ZSet 拉取
  - 合并排序后分页返回（cursor 分页，按时间倒序）
- 发现页 Feed 拉取全局热度池，按评分降序
- 同城 Feed 需要用户授权位置后获取城市，走 Meilisearch 按城市筛选
- 话题聚合 Feed 通过 `t_note_topic` 关联表 + Redis 缓存返回
- Feed 分页统一使用 cursor（`last_id`）而非 offset，避免数据重复 / 遗漏
- Feed 内容需过滤黑名单用户的笔记

---

### 2.6 搜索模块 `search`

| 功能 | 方法 | 路径 | 认证 |
|------|------|------|------|
| 笔记搜索 | `GET` | `/api/search/note` | 否 |
| 用户搜索 | `GET` | `/api/search/user` | 否 |
| 话题搜索 | `GET` | `/api/search/topic` | 否 |
| 搜索建议 | `GET` | `/api/search/suggest` | 否 |
| 热搜榜 | `GET` | `/api/search/hot` | 否 |

**要点：**

- 笔记 / 用户 / 话题均走 Meilisearch 全文检索
- 搜索建议（autocomplete）：前期可简化为 Redis ZSet 按搜索量排名，后期可对接 Meilisearch 的 `suggest` 功能
- 热搜榜：Redis `search:hot` ZSet，按搜索量排名，每小时重算一次
- 笔记搜索后批量查 Redis / MySQL 补全详情信息，过滤黑名单结果

---

### 2.7 通知模块 `notification`

| 功能 | 方法 | 路径 | 认证 |
|------|------|------|------|
| 通知列表 | `GET` | `/api/notification` | 是 |
| 未读计数 | `GET` | `/api/notification/unread-count` | 是 |
| 标记单条已读 | `PUT` | `/api/notification/:id/read` | 是 |
| 全部已读 | `PUT` | `/api/notification/read-all` | 是 |
| WebSocket 连接 | `GET` | `/api/ws` | 是 |

**要点：**

- 通知类型：点赞（`type=1`）、收藏（`type=2`）、评论（`type=3`）、关注（`type=4`）、系统通知（`type=5`）
- 通知由 `notification` MQ Consumer 异步写入 `t_notification` 表
- WebSocket 用于服务端主动推送新通知（前端展示小红点）
- 未读计数用 Redis `user:unread:{uid}` Hash 字段缓存
- 通知支持分页，按 `created_at` 倒序

---

### 2.8 审核模块 `audit`

| 功能 | 方法 | 路径 | 认证 |
|------|------|------|------|
| 敏感词检测 | — | 内部调用 | — |
| 举报笔记 / 评论 / 用户 | `POST` | `/api/report` | 是 |
| 举报列表（管理员） | `GET` | `/api/admin/reports` | 是（管理员） |
| 处理举报（管理员） | `PUT` | `/api/admin/report/:id` | 是（管理员） |

**要点：**

- 敏感词检测在笔记发布和评论发表时自动触发（Aho-Corasick 算法 + 敏感词库）
- 命中敏感词的笔记状态设为 `1审核中`
- 图片审核预留对外接口（如对接阿里云 / 腾讯云内容安全），当前版本不实现
- 管理员接口通过 `role` 字段鉴权

---

### 2.9 话题模块 `topic`

| 功能 | 方法 | 路径 | 认证 |
|------|------|------|------|
| 话题列表 | `GET` | `/api/topic` | 否 |
| 话题详情 | `GET` | `/api/topic/:id` | 否 |
| 创建话题 | `POST` | `/api/topic` | 是 |
| 话题相关笔记 | `GET` | `/api/topic/:id/notes` | 否 |

**要点：**

- 发布笔记时如果携带了话题名，自动查找或创建对应话题
- 话题的 `note_count` 由 MQ Consumer 异步更新
- 话题列表按 `note_count` 降序排列

---

### 2.10 上传模块 `upload`

| 功能 | 方法 | 路径 | 认证 |
|------|------|------|------|
| 获取预签名上传 URL | `POST` | `/api/upload/presign` | 是 |
| 上传完成回调 | `POST` | `/api/upload/callback` | 是 |

**要点：**

- 客户端请求预签名 URL → 直传 MinIO → 上传完成后回调服务端确认
- 预签名 URL 有效期 10 分钟
- 回调时写入 `t_note_image` 记录（URL 存储 MinIO object key）
- 上传限制：单张 10MB，单次 9 张

---

### 2.11 MQ 消费者 `mq/consumer`

| Consumer | 监听 Topic | 职责 |
|----------|-----------|------|
| Fan-out Consumer | `note_publish` | 1. 判断作者粉丝数；2. 粉丝 < 1000 用 Pipeline 批量 ZADD 到各粉丝的 `feed:following` ZSet；3. 粉丝 >= 1000 更新 `feed:author:{author_uid}` ZSet |
| Note Publish Consumer | `note_publish` | 1. 更新 `t_user_count.note_count`；2. 更新 `t_topic.note_count` |
| Search Sync Consumer | `search_sync` | 笔记发布 / 编辑 / 删除时，增量同步至 Meilisearch 索引 |
| Count Consumer | `interaction` | 1. 解析 action（add/remove）；2. `HINCRBY` Redis `note:count:{id}`；3. 每分钟批量同步增量到 MySQL `t_note_count` |
| Count Log Consumer | `interaction` | 将每个计数变更写入 `t_count_log` 表（用于 Redis 故障后数据恢复） |
| Notification Consumer | `notification` | 1. 写入 `t_notification` 表；2. 通过 WebSocket 推送实时通知 |
| Follow Consumer | `follow_event` | 1. 更新 `t_user_count` 关注 / 粉丝数；2. 回填 Feed（新关注的用户最新笔记）；3. 发送关注通知 |

**幂等策略：**

- 所有消息携带唯一 `msg_key`（如 `like:{user_id}:{note_id}`）
- Consumer 端通过 Redis `SETNX msg_key NX EX 3600` 实现去重
- 消费失败重试 3 次后进入死信队列

---

### 2.12 公共基础设施

| 组件 | 包路径 | 说明 |
|------|--------|------|
| JWT 认证中间件 | `internal/middleware/auth.go` | 从 Header 解析 access token，注入当前用户 context；校验 token 是否在黑名单中 |
| 限流中间件 | `internal/middleware/ratelimit.go` | Redis 令牌桶：已登录按 `uid` 限流，未登录按 IP 限流；各接口独立配置速率 |
| 日志中间件 | `internal/middleware/logger.go` | 请求日志记录：method、path、status、latency |
| CORS 中间件 | `internal/middleware/cors.go` | 跨域配置 |
| Snowflake ID | `internal/pkg/snowflake/` | 分布式唯一 ID 生成器，Worker ID 从配置文件读取 |
| 统一响应 | `internal/pkg/response/` | 标准 JSON：`{code: int, msg: string, data: any}` |
| 错误码 | `internal/pkg/errcode/` | 统一定义业务错误码和 HTTP 状态码映射 |
| 敏感词过滤 | `internal/pkg/sensitive/` | Aho-Corasick 算法 + 可配置词库 |
| 配置管理 | `config/` (Viper) | 多环境 yaml：`config.dev.yaml`、`config.prod.yaml`；启动时指定 `--env=dev` |
| 结构化日志 | Zap | 全局 Logger，按环境切换 level（dev=debug，prod=info） |
| API 文档 | Swagger (swaggo) | Handler 层 swag 注释，`GET /swagger/index.html` 访问 |

---

## 三、目录结构

```
redbook/
├── cmd/
│   └── server/
│       └── main.go                # 入口：初始化配置 → 各组件 → 路由 → 启动
├── internal/
│   ├── handler/                   # Gin handler（按模块分文件）
│   │   ├── user.go
│   │   ├── note.go
│   │   ├── interaction.go
│   │   ├── social.go
│   │   ├── feed.go
│   │   ├── search.go
│   │   ├── notification.go
│   │   ├── upload.go
│   │   ├── topic.go
│   │   ├── report.go
│   │   └── admin.go
│   ├── service/                   # 业务逻辑层
│   │   ├── user.go
│   │   ├── note.go
│   │   ├── interaction.go
│   │   ├── social.go
│   │   ├── feed.go
│   │   ├── search.go
│   │   ├── notification.go
│   │   ├── upload.go
│   │   ├── topic.go
│   │   ├── report.go
│   │   └── audit.go
│   ├── repo/                      # 数据访问层
│   │   ├── user.go
│   │   ├── note.go
│   │   ├── interaction.go
│   │   ├── social.go
│   │   ├── feed.go               # Redis Feed 操作
│   │   ├── notification.go
│   │   ├── topic.go
│   │   ├── upload.go
│   │   ├── redis.go              # Redis 连接 + 通用操作封装
│   │   ├── meilisearch.go        # Meilisearch 客户端封装
│   │   └── mysql.go              # GORM 连接初始化
│   ├── model/                     # GORM 模型定义
│   │   ├── user.go
│   │   ├── note.go
│   │   ├── interaction.go
│   │   ├── social.go
│   │   ├── notification.go
│   │   ├── topic.go
│   │   └── report.go
│   ├── middleware/
│   │   ├── auth.go                # JWT 认证
│   │   ├── ratelimit.go           # 令牌桶限流
│   │   ├── logger.go              # 请求日志
│   │   └── cors.go                # 跨域
│   ├── mq/
│   │   ├── producer/              # RocketMQ 生产者封装
│   │   │   └── producer.go
│   │   └── consumer/              # RocketMQ 消费者
│   │       ├── fanout.go          # 粉丝 Feed 扇出
│   │       ├── note_publish.go    # 笔记发布计数更新
│   │       ├── search_sync.go     # Meilisearch 增量同步
│   │       ├── count.go           # 互动计数 + 日志
│   │       ├── notification.go    # 通知写入 + WebSocket 推送
│   │       └── follow.go          # 关注计数 + Feed 回填
│   └── pkg/
│       ├── snowflake/
│       │   └── snowflake.go       # ID 生成器
│       ├── response/
│       │   └── response.go        # 统一响应格式
│       ├── errcode/
│       │   └── errcode.go         # 错误码定义
│       └── sensitive/
│           └── filter.go          # 敏感词过滤（Aho-Corasick）
├── config/
│   ├── config.dev.yaml            # 开发环境配置
│   ├── config.prod.yaml           # 生产环境配置
│   └── config.go                  # Viper 配置结构体
├── docs/
│   ├── design.md                  # 设计文档
│   └── modules.md                 # 本文件
├── scripts/
│   └── schema.sql                 # 数据库建表 DDL
├── go.mod
├── go.sum
└── Makefile
```

---

## 四、请求处理链路示例

### 4.1 点赞链路

```
用户请求 POST /api/note/:id/like
    │
    ├── Middleware: Auth（解析 JWT，注入 uid）
    ├── Middleware: RateLimit（令牌桶限流）
    ├── Middleware: Logger
    │
    ├── Handler.Like()
    │   ├── Service.Like()
    │   │   ├── Repo.InsertLike()       → INSERT IGNORE INTO t_like（幂等）
    │   │   ├── Repo.CheckBlacklist()   → 被拉黑则拒绝
    │   │   ├── MQ.Publish(interaction) → msg_key: like:{uid}:{note_id}, action: add
    │   │   └── Response.OK()
    │
    ├── [异步] Count Consumer
    │   ├── Redis.SETNX(msg_key)        → 去重
    │   ├── Redis.HINCRBY(note:count:{id}, like_count, 1)
    │   └── Repo.InsertCountLog()       → 写入 t_count_log
    │
    ├── [异步] Notification Consumer
    │   ├── 写入 t_notification（作者收到点赞通知）
    │   └── WebSocket 推送
    │
    ├── [定时 1min] Count Sync
    │   ├── 扫描 t_count_log 最近 1 分钟的增量
    │   ├── 批量 UPDATE t_note_count
    │   └── 清理已同步的 log 记录
```

### 4.2 发布笔记 → Feed 扇出链路

```
用户请求 POST /api/note
    │
    ├── Handler.Publish()
    │   ├── Sensitive.Filter(content)        → 敏感词检测
    │   ├── Repo.InsertNote()               → INSERT INTO t_note（status=审核结果）
    │   ├── Repo.InsertNoteImages()          → INSERT INTO t_note_image
    │   ├── Repo.InsertNoteTopics()          → INSERT INTO t_note_topic（自动查找/创建话题）
    │   ├── MQ.Publish(note_publish)         → {note_id, user_id, content, city, ...}
    │   └── Response.OK()
    │
    ├── [异步] Fan-out Consumer
    │   ├── Repo.GetFollowerCount(user_id)
    │   ├── 粉丝 < 1000:
    │   │   ├── Repo.GetFollowers(user_id)        → 分页取所有粉丝 uid
    │   │   └── Redis.Pipeline {                  → 批量 ZADD
    │   │         ZADD feed:following:{uid1} ts note_id
    │   │         ZADD feed:following:{uid2} ts note_id
    │   │         ...
    │   │         ZREMRANGEBYRANK (裁剪至 5000)
    │   │       }
    │   └── 粉丝 >= 1000:
    │       └── Redis.ZADD feed:author:{user_id} ts note_id
    │
    ├── [异步] Search Sync Consumer
    │   └── Meilisearch.AddDocument(note)
    │
    └── [异步] Note Publish Consumer
        ├── Repo.UpdateUserNoteCount(user_id)      → user_count + 1
        └── Repo.UpdateTopicNoteCount(topic_ids)   → 各话题 note_count + 1
```

### 4.3 Feed 读取链路

```
用户请求 GET /api/feed/following?cursor=xxx&limit=20
    │
    ├── Handler.FollowingFeed()
    │   ├── Service.GetFollowingFeed(uid, cursor, limit)
    │   │   ├── Repo.GetFollowingIds(uid)                  → 从 Redis user:following:{uid} 获取关注列表
    │   │   ├── Repo.GetBlacklist(uid)                     → 过滤黑名单用户
    │   │   │
    │   │   ├── 取自己的 feed:following:{uid} ZSet          → 已推送的小 V 笔记
    │   │   │
    │   │   ├── for each 大 V:                             → 读时拉取
    │   │   │     Repo.ZRevRange(feed:author:{author_uid})  → 取该大 V 最新 N 条
    │   │   │
    │   │   ├── 合并两路数据，按时间戳降序排序
    │   │   ├── 分页（取 cursor 之后的 20 条）
    │   │   ├── BatchQueryNoteDetail(note_ids)             → 补全笔记详情（优先 Redis，fallback MySQL）
    │   │   └── BatchQueryUserInfo(user_ids)               → 补全作者信息
    │   │
    │   └── Response.Paginated(note_list, next_cursor, has_more)
```

---

## 五、Redis 数据结构

| Key 模式 | 类型 | 说明 | TTL |
|-----------|------|------|-----|
| `user:{id}` | Hash | 用户基本信息缓存 | 24h |
| `note:{id}` | Hash | 笔记详情缓存 | 12h |
| `note:count:{note_id}` | Hash | like / collect / comment / share / view | 30d（每次 HINCRBY 续期） |
| `user:count:{user_id}` | Hash | 用户维度计数 | 持久 |
| `feed:following:{uid}` | ZSet | 关注 Feed 时间线（小V推送） | 持久，裁剪 5000 条 |
| `feed:author:{uid}` | ZSet | 作者笔记列表（大V读时拉取用） | 持久，裁剪 200 条 |
| `user:following:{uid}` | Set | 关注用户集合（判断关系） | 持久 |
| `user:blacklist:{uid}` | Set | 拉黑用户集合 | 持久 |
| `user:unread:{uid}` | Hash | 各类型未读通知计数 | 持久 |
| `history:{uid}` | ZSet | 浏览历史（score=时间戳） | 持久，裁剪 500 条 |
| `note:view:{note_id}` | HyperLogLog | 去重浏览量 | 30d |
| `hot:rank` | ZSet | 全局热度排行 | 持久，每 10min 重算 |
| `search:hot` | ZSet | 热搜词 | 持久，每小时重算 |
| `sms:code:{phone}` | String | 短信验证码 | 5min |
| `sms:limit:{phone}` | String | 发送频率限制 | 1min |
| `token:black:{jti}` | String | JWT 黑名单（主动登出） | 与 token 剩余有效期一致 |
| `rate:api:{uid}` | String | 按用户限流 | 滑动窗口 1s |
| `rate:api:ip:{ip}` | String | 按 IP 限流 | 滑动窗口 1s |

---

## 六、MQ Topic 设计

| Topic | Producer | Consumer | 职责 |
|-------|----------|----------|------|
| `note_publish` | 笔记发布 | Fan-out、Note Publish | Feed 扇出 + 用户/话题计数更新 |
| `search_sync` | 笔记 CRUD | Search Sync | Meilisearch 增量同步 |
| `interaction` | 点赞/收藏/评论/转发 | Count、Count Log | Redis 计数更新 + 日志落库 |
| `follow_event` | 关注/取关 | Follow | 用户计数 + Feed 回填 + 通知 |
| `notification` | 各 consumer 投递 | Notification | 写入通知表 + WebSocket 推送 |

**通用消息结构：**

```json
{
  "msg_key": "like:12345:67890",
  "action": "add",
  "user_id": 12345,
  "target_type": "note",
  "target_id": 67890,
  "timestamp": 1716825600,
  "ext": {}
}
```
