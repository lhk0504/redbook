# RedBook — 仿小红书分布式图文社交系统设计文档

## 一、项目概述

RedBook 是一个仿小红书的分布式图文社交系统，支持笔记发布、互动（点赞/收藏/评论）、社交（关注/拉黑）、Feed 流、搜索等功能。

**核心目标**：高并发、高可用、高可靠性。

**架构风格**：单体应用 + 垂直切片模块化，模块间通过接口解耦，为未来拆分微服务预留扩展性。

---

## 二、技术栈

| 层级 | 技术 | 用途 |
|------|------|------|
| Web 框架 | Gin | 路由、中间件、参数校验 |
| ORM | GORM | MySQL 操作、软删除、自动迁移 |
| 数据库 | MySQL 8.0 | 持久化存储 |
| 缓存 | Redis 7 + RedisBloom | 热数据缓存、计数器、Feed 流、布隆过滤器 |
| 消息队列 | RocketMQ | 异步解耦、最终一致性 |
| 搜索引擎 | Meilisearch | 全文检索（待接入） |
| 对象存储 | MinIO | 图片/视频存储（待接入） |
| 认证 | JWT 双 Token + Redis 白名单 | access(30min) + refresh(7d)，支持主动踢下线 |
| ID 生成 | Snowflake | 分布式唯一 ID，避免自增暴露业务量 |
| 日志 | Zap + Lumberjack | 结构化日志 + 日志轮转 |
| 配置 | Viper | 多环境 YAML 配置 + 热加载 |
| Lua 脚本 | Redis Lua | 点赞/取消赞原子操作 |
| 请求合并 | singleflight | 防止缓存击穿 |

---

## 三、架构设计

### 3.1 分层架构

```
┌─────────────────────────────────────────────────┐
│                   HTTP Router                    │
│              (internal/http/router.go)           │
├─────────┬──────────┬──────────┬─────────────────┤
│  user   │   note   │ interact │  social/feed/.. │
│ handler │ handler  │ handler  │    handler      │
├─────────┼──────────┼──────────┼─────────────────┤
│  user   │   note   │ interact │  social/feed/.. │
│ service │ service  │ service  │    service      │
├─────────┼──────────┼──────────┼─────────────────┤
│  user   │   note   │ interact │  social/feed/.. │
│  repo   │  repo    │  repo    │     repo        │
├─────────┴──────────┴──────────┴─────────────────┤
│           MySQL  │  Redis  │  RocketMQ          │
└─────────────────────────────────────────────────┘
```

### 3.2 模块边界原则

- 每个模块只操作自己的数据，不直接查询其他模块的表/缓存
- 模块间通过接口解耦（如 `UserQuerier` 接口）
- 缓存归属明确：谁的数据谁管缓存
- 适配器（Adapter）在 `http/adapter.go` 中桥接模块

### 3.3 目录结构

```
redbook/
├── cmd/server/main.go           # 入口：初始化配置 → 组件 → 路由 → 启动
├── config/
│   ├── config.go                # Viper 配置结构体
│   └── config.dev.yaml          # 开发环境配置
├── scripts/
│   ├── schema.sql               # 数据库建表 DDL
│   └── lua/                     # Redis Lua 脚本
│       ├── like_save.lua        # 点赞原子操作
│       └── like_remove.lua      # 取消点赞原子操作
├── internal/
│   ├── http/
│   │   ├── router.go            # 路由注册
│   │   └── adapter.go           # 模块间适配器
│   ├── middleware/
│   │   ├── auth.go              # JWT 认证中间件
│   │   └── logger.go            # Zap 日志中间件
│   ├── user/                    # 用户模块
│   ├── note/                    # 笔记模块
│   ├── interaction/             # 互动模块（点赞/收藏/评论）
│   ├── social/                  # 社交模块（关注/拉黑）
│   ├── feed/                    # Feed 流模块
│   ├── search/                  # 搜索模块
│   ├── notification/            # 通知模块
│   ├── audit/                   # 审核模块
│   ├── topic/                   # 话题模块
│   ├── upload/                  # 上传模块
│   ├── mq/
│   │   ├── entity.go            # 本地消息表实体
│   │   ├── worker.go            # 后台轮询 worker
│   │   ├── producer/            # MQ 生产者
│   │   └── consumer/            # MQ 消费者
│   └── pkg/
│       ├── cache/key.go         # Redis key 集中管理
│       ├── errcode/errcode.go   # 统一错误码
│       ├── response/response.go # 统一响应格式
│       ├── jwt/jwt.go           # JWT 双 Token
│       ├── redis/redis.go       # Redis 连接 + 布隆过滤器
│       └── snowflake/           # ID 生成器
├── go.mod
└── go.sum
```

---

## 四、模块设计

### 4.1 用户模块 `user`

**职责**：注册、登录、Token 管理、用户信息查询。

| 接口 | 方法 | 路径 | 认证 | 状态 |
|------|------|------|------|------|
| 注册 | POST | `/api/user/register` | 否 | ✅ |
| 登录 | POST | `/api/user/login` | 否 | ✅ |
| 刷新 Token | POST | `/api/user/refresh` | 否 | ✅ |
| 登出 | POST | `/api/user/logout` | 是 | ✅ |
| 获取自己的资料 | GET | `/api/user/me` | 是 | 待实现 |
| 获取他人主页 | GET | `/api/user/:uid` | 否 | 待实现 |
| 编辑资料 | PUT | `/api/user/profile` | 是 | 待实现 |

**设计要点**：
- 双 Token 机制：access(30min) + refresh(7d)，Redis 白名单控制有效期
- 登出时删除 Redis 白名单，立即失效
- 密码 bcrypt 加密存储
- 用户信息缓存 `user:{id}` Hash，TTL 24h，由 UserService 内部管理
- 通过 `UserQuerier` 接口对外提供用户查询，不暴露内部实现

**ID/UID 规范**：
- `ID` (int64, Snowflake) — 内部主标识，用于 MySQL 关联、Redis key、Service 参数
- `UID` (string, 小红书号) — 对外展示，用于 API 响应、JWT Claims
- JWT Claims 同时存储 `UserID` 和 `UID`

---

### 4.2 笔记模块 `note`

**职责**：笔记 CRUD、草稿管理、笔记详情查询。

| 接口 | 方法 | 路径 | 认证 | 状态 |
|------|------|------|------|------|
| 发布笔记 | POST | `/api/note` | 是 | ✅ |
| 保存草稿 | POST | `/api/note/draft` | 是 | ✅ |
| 草稿转发布 | PUT | `/api/note/:id/publish` | 是 | ✅ |
| 笔记详情 | GET | `/api/note/:id` | 否 | ✅ |
| 用户笔记列表 | GET | `/api/user/:uid/notes` | 否 | ✅ |
| 编辑笔记 | PUT | `/api/note/:id` | 是 | 待实现 |
| 删除笔记 | DELETE | `/api/note/:id` | 是 | 待实现 |

**设计要点**：
- 笔记状态机：草稿(0) → 审核中(1) → 已发布(2) / 违规(3)
- 发布时写本地消息表（Outbox Pattern），MQ 异步触发审核
- 图片和标签以 JSON 数组内嵌在笔记表中
- **缓存策略（三级）**：
  - Bloom Filter 快速判断存在性（拦截穿透）
  - Redis `note:{id}` Hash 缓存笔记详情（不含作者信息）
  - 缓存 miss 回源 MySQL，singleflight 合并并发请求防击穿
  - 异步回填缓存
- **用户信息获取**：通过 `UserQuerier` 接口查询，UserService 内部管理用户缓存
- **批量查询**：Pipeline 批量查笔记缓存 + 批量查用户信息

---

### 4.3 互动模块 `interaction`

**职责**：点赞、收藏（含收藏夹）、评论（楼中楼）、转发。

#### 4.3.1 点赞

| 接口 | 方法 | 路径 | 认证 | 状态 |
|------|------|------|------|------|
| 点赞/取消赞 | POST | `/api/like` | 是 | ✅ |
| 是否已赞 | POST | `/api/like/status` | 是 | ✅ |

**请求格式**：
```json
// 点赞/取消赞
POST /api/like
{ "note_id": 123, "action": 1 }  // 1=点赞 2=取消

// 是否已赞
POST /api/like/status
{ "note_id": 123 }
```

**点赞链路**：
```
POST /api/like
  → Redis Lua 原子操作：
      1. ZADD user:liked:{uid}        (用户点赞列表，全量保留)
      2. ZADD note:liked:{note_id}    (笔记点赞用户，裁剪最近 1000)
      3. HINCRBY note:{note_id} like_count +1
      → 返回 like_count
  → 直接发 MQ（快速路径，重试 3 次）
      └─ 失败 → 写 t_local_message 兜底
  → 返回响应

[异步] LikeConsumer:
  → INSERT IGNORE INTO t_like
```

**取消赞链路**：
```
POST /api/like
  → Redis Lua 原子操作：
      1. ZREM user:liked:{uid}
      2. ZREM note:liked:{note_id}
      3. HINCRBY note:{note_id} like_count -1
      → 返回 like_count
  → 直接发 MQ
  → 返回响应

[异步] LikeConsumer:
  → UPDATE t_like SET is_deleted=1
```

**设计要点**：
- Redis ZSet 存储用户点赞列表和笔记点赞用户列表（永不过期）
- 点赞数从 `note:{id}` Hash 的 `like_count` 字段读取（非 ZCARD）
- t_like 表使用逻辑删除（`is_deleted` 字段），允许重新点赞
- 唯一索引 `uk_user_note(user_id, note_id, is_deleted)` 支持软删除后重新点赞
- MQ topic：`redbook-interaction_like`
- 异步策略：高频操作先直接发 MQ，失败才写本地消息表兜底

#### 4.3.2 收藏（待实现）

| 接口 | 方法 | 路径 | 认证 |
|------|------|------|------|
| 收藏/取消收藏 | POST | `/api/collect` | 是 |
| 收藏夹列表 | GET | `/api/collect/folders` | 是 |
| 创建收藏夹 | POST | `/api/collect/folder` | 是 |

#### 4.3.3 评论（待实现）

| 接口 | 方法 | 路径 | 认证 |
|------|------|------|------|
| 发表评论 | POST | `/api/comment` | 是 |
| 楼中楼回复 | POST | `/api/comment/:id/reply` | 是 |
| 评论列表 | GET | `/api/note/:id/comments` | 否 |
| 删除评论 | DELETE | `/api/comment/:id` | 是 |

**楼中楼设计**：
- 一级评论：`parent_id=0, reply_to=0, reply_uid=0`
- 回复：`parent_id=根评论ID, reply_to=目标评论ID, reply_uid=目标用户ID`

---

### 4.4 社交模块 `social`（待实现）

| 接口 | 方法 | 路径 | 认证 |
|------|------|------|------|
| 关注 | POST | `/api/user/:uid/follow` | 是 |
| 取关 | DELETE | `/api/user/:uid/follow` | 是 |
| 关注列表 | GET | `/api/user/:uid/following` | 否 |
| 粉丝列表 | GET | `/api/user/:uid/followers` | 否 |
| 拉黑 | POST | `/api/user/:uid/block` | 是 |
| 解除拉黑 | DELETE | `/api/user/:uid/block` | 是 |

---

### 4.5 Feed 模块 `feed`（待实现）

| 接口 | 方法 | 路径 | 认证 |
|------|------|------|------|
| 关注 Feed | GET | `/api/feed/following` | 是 |
| 发现 Feed | GET | `/api/feed/discover` | 否 |
| 同城 Feed | GET | `/api/feed/city` | 否 |
| 话题 Feed | GET | `/api/feed/topic/:id` | 否 |
| 浏览历史 | GET | `/api/feed/history` | 是 |

**推拉结合策略**：
- 粉丝 < 1000（小V）：发布时推送到 `feed:following:{uid}` ZSet
- 粉丝 >= 1000（大V）：不推，读时从 `feed:author:{uid}` 拉取
- 合并排序后游标分页返回

---

### 4.6 搜索模块 `search`（待实现）

| 接口 | 方法 | 路径 | 认证 |
|------|------|------|------|
| 笔记搜索 | GET | `/api/search/note` | 否 |
| 用户搜索 | GET | `/api/search/user` | 否 |
| 话题搜索 | GET | `/api/search/topic` | 否 |
| 热搜榜 | GET | `/api/search/hot` | 否 |

---

### 4.7 通知模块 `notification`（待实现）

| 接口 | 方法 | 路径 | 认证 |
|------|------|------|------|
| 通知列表 | GET | `/api/notification` | 是 |
| 未读计数 | GET | `/api/notification/unread` | 是 |
| 标记已读 | PUT | `/api/notification/:id/read` | 是 |
| 全部已读 | PUT | `/api/notification/read-all` | 是 |

---

### 4.8 审核模块 `audit`（待实现）

- 敏感词过滤（Aho-Corasick）
- 图片审核（对接第三方服务）
- 举报处理

---

### 4.9 话题模块 `topic`（待实现）

| 接口 | 方法 | 路径 | 认证 |
|------|------|------|------|
| 话题列表 | GET | `/api/topic` | 否 |
| 话题详情 | GET | `/api/topic/:id` | 否 |

---

### 4.10 上传模块 `upload`（待实现）

- MinIO 预签名 URL 上传
- 缩略图生成

---

## 五、数据库设计

### 5.1 表清单

| 表名 | 说明 | 软删除 | 状态 |
|------|------|--------|------|
| `t_user` | 用户表 | deleted_at | ✅ |
| `t_user_count` | 用户计数表 | — | ✅ |
| `t_note` | 笔记表 | deleted_at | ✅ |
| `t_note_count` | 笔记计数表 | — | ✅ |
| `t_topic` | 话题表 | — | ✅ |
| `t_note_topic` | 笔记-话题关联 | — | ✅ |
| `t_like` | 点赞表 | is_deleted | ✅ |
| `t_collect_folder` | 收藏夹表 | — | 待实现 |
| `t_collect` | 收藏表 | — | 待实现 |
| `t_comment` | 评论表 | status 字段 | 待实现 |
| `t_follow` | 关注表 | — | 待实现 |
| `t_blacklist` | 黑名单表 | — | 待实现 |
| `t_notification` | 通知表 | — | 待实现 |
| `t_report` | 举报表 | — | 待实现 |
| `t_count_log` | 计数变更日志 | — | 待实现 |
| `t_local_message` | 本地消息表 | — | ✅ |

### 5.2 设计原则

- 主键统一使用 Snowflake BIGINT，不依赖 auto_increment
- 计数独立成表，通过 MQ 异步更新，避免热点行锁
- 表名加 `t_` 前缀避免 MySQL 保留字冲突
- 逻辑删除使用 `is_deleted`（TINYINT）或 `deleted_at`（DATETIME），视场景选择

---

## 六、Redis 设计

### 6.1 Key 规范

| Key 模式 | 类型 | 说明 | TTL |
|-----------|------|------|-----|
| `user:profile:{id}` | Hash | 用户信息缓存 | 24h |
| `note:{id}` | Hash | 笔记详情 + 计数（like_count 等） | 12h + 随机 30min |
| `user:notes:{id}` | ZSet | 用户笔记索引（score=时间戳） | 永不过期 |
| `user:liked:{id}` | ZSet | 用户点赞列表（全量，score=时间戳） | 永不过期 |
| `note:liked:{id}` | ZSet | 笔记点赞用户（最近 1000，score=时间戳） | 永不过期 |
| `access:{uid}:{jti}` | String | access token 白名单 | 与 token 同期 |
| `refresh:{uid}:{jti}` | String | refresh token 白名单 | 与 token 同期 |
| `note:bloom:exists` | Bloom Filter | 笔记存在性判断 | 持久 |

### 6.2 设计要点

- 笔记详情和计数在同一个 Hash 中（`note:{id}`），减少查询次数
- 用户信息和笔记详情分开存储，修改用户资料只需覆盖 `user:profile:{id}`
- 点赞使用 ZSet 而非 Hash 计数，支持列表查询和去重判断
- 布隆过滤器在 Redis 初始化时创建，已存在则跳过（不重建）

---

## 七、MQ 设计

### 7.1 Topic 规划

| Topic | 用途 | Producer | Consumer |
|-------|------|----------|----------|
| `note_publish` | 笔记发布 | 笔记模块 | 审核消费者（status 1→2 + 缓存预热） |
| `redbook-interaction_like` | 点赞/取消赞 | 互动模块 | 点赞消费者（写/逻辑删除 t_like） |
| `redbook-interaction_collect` | 收藏/取消收藏 | 互动模块 | 收藏消费者（待实现） |
| `redbook-interaction_comment` | 评论 | 互动模块 | 评论消费者（待实现） |
| `redbook-social_follow` | 关注/取关 | 社交模块 | 关注消费者（待实现） |
| `redbook-notification` | 通知 | 各模块 | 通知消费者（待实现） |

### 7.2 消息发送策略

| 场景 | 策略 | 理由 |
|------|------|------|
| 笔记发布 | 本地消息表（Outbox Pattern） | 低频操作，可靠性优先 |
| 点赞/取消赞 | 直接发 MQ + 本地消息表兜底 | 高频操作，QPS 优先 |
| 收藏/评论 | 直接发 MQ + 本地消息表兜底 | 中频操作 |
| 通知 | 各 Consumer 二次投递 | 解耦 |

### 7.3 幂等消费

- 消息携带唯一 key（如 `like:{user_id}:{note_id}`）
- DB 唯一索引兜底（INSERT IGNORE / ON DUPLICATE KEY）
- 逻辑删除使用 `is_deleted` 字段，唯一索引包含该字段

---

## 八、关键设计模式

### 8.1 缓存击穿防护（singleflight）

```
请求 → Bloom Filter → Redis Cache
                          ├─ 命中 → 返回
                          └─ 未命中 → singleflight.Do()
                                        ├─ 双重检查缓存
                                        ├─ 回源 MySQL
                                        └─ 异步回填缓存
```

### 8.2 模块解耦（依赖注入）

```
note 包定义 UserQuerier 接口
  ↑ 实现
http/adapter.go 中的 userQuerierAdapter
  ↓ 包装
user.UserService（内部管理用户缓存）
```

### 8.3 计数最终一致性

```
互动操作 → Redis 原子操作（Lua 脚本）→ 立即返回最新计数
         → MQ 异步 → Consumer 写 DB
```

### 8.4 Feed 推拉结合

```
发布笔记 → MQ → Fan-out Consumer
  ├─ 粉丝 < 1000：ZADD feed:following:{uid}
  └─ 粉丝 >= 1000：不推，读时拉取 feed:author:{uid}
```

---

## 九、API 响应格式

### 成功响应
```json
{
  "code": 0,
  "message": "ok",
  "data": { ... }
}
```

### 错误响应
```json
{
  "code": 10201,
  "message": "user not found"
}
```

### 分页响应
```json
{
  "code": 0,
  "message": "ok",
  "data": {
    "list": [...],
    "next_cursor": 123456,
    "has_more": true
  }
}
```

### 错误码分段

| 段 | 范围 | 说明 |
|----|------|------|
| 成功 | 0 | ok |
| 参数错误 | 10001-10099 | 请求参数不合法 |
| 认证错误 | 10101-10199 | Token 相关 |
| 业务错误 | 10201-10299 | 业务逻辑异常 |
| 系统错误 | 10301-10399 | 基础设施异常 |
| 限流错误 | 10401-10499 | 触发限流 |

---

## 十、实现状态

| 模块 | Entity | Repo | Service | Handler | MQ Consumer | 状态 |
|------|--------|------|---------|---------|-------------|------|
| 用户 | ✅ | ✅ | ✅ | ✅ | — | 基本完成 |
| 笔记 | ✅ | ✅ | ✅ | ✅ | ✅ | 基本完成 |
| 点赞 | ✅ | — | ✅ | ✅ | ✅ | 基本完成 |
| 收藏 | ✅ | — | — | — | — | 待实现 |
| 评论 | ✅ | — | — | — | — | 待实现 |
| 社交 | ✅ | — | — | — | — | 待实现 |
| Feed | ✅ | — | — | — | — | 待实现 |
| 搜索 | — | — | — | — | — | 待实现 |
| 通知 | ✅ | — | — | — | — | 待实现 |
| 审核 | ✅ | — | — | — | — | 待实现 |
| 话题 | ✅ | — | — | — | — | 待实现 |
| 上传 | — | — | — | — | — | 待实现 |
