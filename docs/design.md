# RedBook — 仿小红书分布式图文社交系统设计文档

## 一、技术栈

| 层级 | 技术 | 说明 |
|------|------|------|
| Web 框架 | Gin | 路由、中间件、参数校验 |
| ORM | GORM | MySQL 操作，软删除，自动迁移 |
| 数据库 | MySQL 8.0 | 持久化存储 |
| 缓存 | Redis 7 | 热数据缓存、计数器、Feed 流、分布式锁 |
| 消息队列 | RocketMQ | 异步解耦、最终一致性 |
| 搜索引擎 | Meilisearch | 笔记/用户/话题全文检索（轻量易部署） |
| 对象存储 | MinIO | 图片/视频存储，兼容 S3 协议 |
| 认证 | JWT + Redis | 双 token（access+refresh），支持主动踢下线 |
| ID 生成 | Snowflake | 分布式唯一 ID，避免自增暴露业务量 |
| 参数校验 | go-playground/validator | 结构体 tag 校验 |
| 配置管理 | Viper | 多环境配置，支持热加载 |
| 日志 | Zap | 结构化日志，高性能 |
| API 文档 | Swagger (swaggo) | 自动生成 OpenAPI 文档 |
| 限流 | Redis 令牌桶 | 接口级限流，防刷 |

---

## 二、功能模块

### 2.1 核心功能

| 模块 | 功能点 |
|------|--------|
| 用户 | 注册(手机号+验证码)、密码登录、Token刷新、个人主页、编辑资料 |
| 笔记 | 发布图文(多图+正文+标签+话题)、编辑、删除、草稿箱、定时发布 |
| 互动 | 点赞、收藏(支持收藏夹)、评论(楼中楼)、转发 |
| 社交 | 关注/取关、粉丝列表、互关好友、拉黑 |
| Feed | 发现页(推荐流)、关注页(时间线)、同城、话题聚合 |
| 搜索 | 笔记搜索、用户搜索、话题搜索、搜索建议、热搜榜 |
| 通知 | 点赞/评论/关注/系统通知，未读计数，已读标记 |
| 审核 | 文本敏感词过滤、图片审核(预留接口)、举报 |

### 2.2 辅助功能

| 模块 | 功能点 |
|------|--------|
| 图片处理 | 上传 → 缩略图 → 水印 → CDN分发 |
| 热榜 | 浏览/点赞/评论加权热度排行 |
| 浏览历史 | Redis ZSet 保留最近500条 |
| 黑名单 | 拉黑后互不可见，不推荐 |

---

## 三、数据库设计（MySQL）

> **设计原则：**
> - 主键使用 Snowflake BIGINT，不依赖 auto_increment
> - GORM 软删除（deleted_at）
> - 计数独立成表，MQ 异步更新，避免热点行锁
> - 表名加 `t_` 前缀，避免 MySQL 保留字冲突

### 3.1 用户表 `t_user`

```sql
CREATE TABLE `t_user` (
  `id`         BIGINT       NOT NULL COMMENT 'Snowflake ID',
  `uid`        VARCHAR(32)  NOT NULL COMMENT '小红书号',
  `nickname`   VARCHAR(64)  NOT NULL DEFAULT '',
  `avatar`     VARCHAR(512) NOT NULL DEFAULT '',
  `gender`     TINYINT      NOT NULL DEFAULT 0 COMMENT '0未知 1男 2女',
  `birthday`   DATE         DEFAULT NULL,
  `bio`        VARCHAR(255) NOT NULL DEFAULT '',
  `phone`      VARCHAR(20)  NOT NULL DEFAULT '',
  `password`   VARCHAR(128) NOT NULL DEFAULT '' COMMENT 'bcrypt',
  `status`     TINYINT      NOT NULL DEFAULT 1 COMMENT '1正常 2禁用 3注销',
  `created_at` DATETIME     NOT NULL DEFAULT CURRENT_TIMESTAMP,
  `updated_at` DATETIME     NOT NULL DEFAULT CURRENT_TIMESTAMP ON UPDATE CURRENT_TIMESTAMP,
  `deleted_at` DATETIME     DEFAULT NULL,
  PRIMARY KEY (`id`),
  UNIQUE KEY `uk_uid` (`uid`),
  UNIQUE KEY `uk_phone` (`phone`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;
```

### 3.2 用户计数表 `t_user_count`

```sql
CREATE TABLE `t_user_count` (
  `user_id`         BIGINT       NOT NULL,
  `note_count`      INT UNSIGNED NOT NULL DEFAULT 0,
  `follower_count`  INT UNSIGNED NOT NULL DEFAULT 0,
  `following_count` INT UNSIGNED NOT NULL DEFAULT 0,
  `liked_count`     INT UNSIGNED NOT NULL DEFAULT 0 COMMENT '获赞总数',
  `collected_count` INT UNSIGNED NOT NULL DEFAULT 0 COMMENT '被收藏总数',
  `updated_at`      DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP ON UPDATE CURRENT_TIMESTAMP,
  PRIMARY KEY (`user_id`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;
```

### 3.3 笔记表 `t_note`

```sql
CREATE TABLE `t_note` (
  `id`         BIGINT       NOT NULL COMMENT 'Snowflake ID',
  `user_id`    BIGINT       NOT NULL,
  `title`      VARCHAR(128) NOT NULL DEFAULT '',
  `content`    TEXT         NOT NULL,
  `type`       TINYINT      NOT NULL DEFAULT 1 COMMENT '1图文 2视频',
  `status`     TINYINT      NOT NULL DEFAULT 0 COMMENT '0草稿 1审核中 2已发布 3违规',
  `visibility` TINYINT      NOT NULL DEFAULT 1 COMMENT '1公开 2仅自己',
  `longitude`  DECIMAL(10,7) DEFAULT NULL,
  `latitude`   DECIMAL(10,7) DEFAULT NULL,
  `city`       VARCHAR(64)  NOT NULL DEFAULT '',
  `created_at` DATETIME     NOT NULL DEFAULT CURRENT_TIMESTAMP,
  `updated_at` DATETIME     NOT NULL DEFAULT CURRENT_TIMESTAMP ON UPDATE CURRENT_TIMESTAMP,
  `deleted_at` DATETIME     DEFAULT NULL,
  PRIMARY KEY (`id`),
  KEY `idx_user_status` (`user_id`, `status`, `created_at`),
  KEY `idx_city_created` (`city`, `created_at`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;
```

### 3.4 笔记图片表 `t_note_image`

```sql
CREATE TABLE `t_note_image` (
  `id`      BIGINT       NOT NULL,
  `note_id` BIGINT       NOT NULL,
  `url`     VARCHAR(512) NOT NULL COMMENT 'MinIO object key',
  `width`   INT UNSIGNED NOT NULL DEFAULT 0,
  `height`  INT UNSIGNED NOT NULL DEFAULT 0,
  `sort`    SMALLINT UNSIGNED NOT NULL DEFAULT 0,
  PRIMARY KEY (`id`),
  KEY `idx_note` (`note_id`, `sort`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;
```

### 3.5 笔记计数表 `t_note_count`

```sql
CREATE TABLE `t_note_count` (
  `note_id`       BIGINT       NOT NULL,
  `like_count`    INT UNSIGNED NOT NULL DEFAULT 0,
  `collect_count` INT UNSIGNED NOT NULL DEFAULT 0,
  `comment_count` INT UNSIGNED NOT NULL DEFAULT 0,
  `share_count`   INT UNSIGNED NOT NULL DEFAULT 0,
  `view_count`    BIGINT UNSIGNED NOT NULL DEFAULT 0,
  `updated_at`    DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP ON UPDATE CURRENT_TIMESTAMP,
  PRIMARY KEY (`note_id`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;
```

### 3.6 话题表 `t_topic`

```sql
CREATE TABLE `t_topic` (
  `id`         BIGINT       NOT NULL,
  `name`       VARCHAR(64)  NOT NULL,
  `cover`      VARCHAR(512) NOT NULL DEFAULT '',
  `note_count` INT UNSIGNED NOT NULL DEFAULT 0,
  `status`     TINYINT      NOT NULL DEFAULT 1 COMMENT '1正常 2隐藏',
  `created_at` DATETIME     NOT NULL DEFAULT CURRENT_TIMESTAMP,
  PRIMARY KEY (`id`),
  UNIQUE KEY `uk_name` (`name`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;
```

### 3.7 笔记-话题关联表 `t_note_topic`

```sql
CREATE TABLE `t_note_topic` (
  `id`       BIGINT NOT NULL,
  `note_id`  BIGINT NOT NULL,
  `topic_id` BIGINT NOT NULL,
  PRIMARY KEY (`id`),
  UNIQUE KEY `uk_note_topic` (`note_id`, `topic_id`),
  KEY `idx_topic` (`topic_id`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;
```

### 3.8 点赞表 `t_like`

```sql
CREATE TABLE `t_like` (
  `id`         BIGINT   NOT NULL,
  `user_id`    BIGINT   NOT NULL,
  `note_id`    BIGINT   NOT NULL,
  `created_at` DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
  PRIMARY KEY (`id`),
  UNIQUE KEY `uk_user_note` (`user_id`, `note_id`),
  KEY `idx_note` (`note_id`, `created_at`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;
```

### 3.9 收藏夹表 `t_collect_folder`

```sql
CREATE TABLE `t_collect_folder` (
  `id`         BIGINT       NOT NULL,
  `user_id`    BIGINT       NOT NULL,
  `name`       VARCHAR(64)  NOT NULL DEFAULT '默认收藏夹',
  `is_public`  TINYINT      NOT NULL DEFAULT 1 COMMENT '1公开 0私密',
  `count`      INT UNSIGNED NOT NULL DEFAULT 0,
  `created_at` DATETIME     NOT NULL DEFAULT CURRENT_TIMESTAMP,
  PRIMARY KEY (`id`),
  KEY `idx_user` (`user_id`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;
```

### 3.10 收藏表 `t_collect`

```sql
CREATE TABLE `t_collect` (
  `id`         BIGINT   NOT NULL,
  `user_id`    BIGINT   NOT NULL,
  `note_id`    BIGINT   NOT NULL,
  `folder_id`  BIGINT   NOT NULL DEFAULT 0 COMMENT '所属收藏夹，0为默认',
  `created_at` DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
  PRIMARY KEY (`id`),
  UNIQUE KEY `uk_user_note` (`user_id`, `note_id`),
  KEY `idx_folder` (`folder_id`, `created_at`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;
```

### 3.11 评论表 `t_comment`（楼中楼）

```sql
CREATE TABLE `t_comment` (
  `id`         BIGINT        NOT NULL,
  `note_id`    BIGINT        NOT NULL,
  `user_id`    BIGINT        NOT NULL,
  `parent_id`  BIGINT        NOT NULL DEFAULT 0 COMMENT '根评论ID，0=顶级',
  `reply_to`   BIGINT        NOT NULL DEFAULT 0 COMMENT '回复目标评论ID',
  `reply_uid`  BIGINT        NOT NULL DEFAULT 0 COMMENT '回复目标用户ID',
  `content`    VARCHAR(1000) NOT NULL,
  `like_count` INT UNSIGNED  NOT NULL DEFAULT 0,
  `status`     TINYINT       NOT NULL DEFAULT 1 COMMENT '1正常 2删除',
  `created_at` DATETIME      NOT NULL DEFAULT CURRENT_TIMESTAMP,
  PRIMARY KEY (`id`),
  KEY `idx_note_parent` (`note_id`, `parent_id`, `created_at`),
  KEY `idx_user` (`user_id`, `created_at`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;
```

### 3.12 关注表 `t_follow`

```sql
CREATE TABLE `t_follow` (
  `id`          BIGINT   NOT NULL,
  `user_id`     BIGINT   NOT NULL COMMENT '关注者',
  `followed_id` BIGINT   NOT NULL COMMENT '被关注者',
  `created_at`  DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
  PRIMARY KEY (`id`),
  UNIQUE KEY `uk_user_followed` (`user_id`, `followed_id`),
  KEY `idx_followed` (`followed_id`, `created_at`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;
```

### 3.13 黑名单表 `t_blacklist`

```sql
CREATE TABLE `t_blacklist` (
  `id`          BIGINT   NOT NULL,
  `user_id`     BIGINT   NOT NULL COMMENT '拉黑者',
  `blocked_id`  BIGINT   NOT NULL COMMENT '被拉黑者',
  `created_at`  DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
  PRIMARY KEY (`id`),
  UNIQUE KEY `uk_user_blocked` (`user_id`, `blocked_id`),
  KEY `idx_blocked` (`blocked_id`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;
```

### 3.14 通知表 `t_notification`

```sql
CREATE TABLE `t_notification` (
  `id`          BIGINT       NOT NULL,
  `user_id`     BIGINT       NOT NULL COMMENT '接收者',
  `sender_id`   BIGINT       NOT NULL DEFAULT 0 COMMENT '触发者，0=系统',
  `type`        TINYINT      NOT NULL COMMENT '1点赞 2收藏 3评论 4关注 5系统',
  `target_type` TINYINT      NOT NULL DEFAULT 0 COMMENT '1笔记 2评论',
  `target_id`   BIGINT       NOT NULL DEFAULT 0,
  `content`     VARCHAR(255) NOT NULL DEFAULT '',
  `is_read`     TINYINT      NOT NULL DEFAULT 0,
  `created_at`  DATETIME     NOT NULL DEFAULT CURRENT_TIMESTAMP,
  PRIMARY KEY (`id`),
  KEY `idx_user_read` (`user_id`, `is_read`, `created_at`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;
```

### 3.15 举报表 `t_report`

```sql
CREATE TABLE `t_report` (
  `id`          BIGINT       NOT NULL,
  `user_id`     BIGINT       NOT NULL COMMENT '举报人',
  `target_type` TINYINT      NOT NULL COMMENT '1笔记 2评论 3用户',
  `target_id`   BIGINT       NOT NULL,
  `reason`      TINYINT      NOT NULL COMMENT '1垃圾广告 2色情 3违法 4其他',
  `description` VARCHAR(500) NOT NULL DEFAULT '',
  `status`      TINYINT      NOT NULL DEFAULT 0 COMMENT '0待处理 1已处理 2已驳回',
  `created_at`  DATETIME     NOT NULL DEFAULT CURRENT_TIMESTAMP,
  PRIMARY KEY (`id`),
  KEY `idx_status` (`status`, `created_at`),
  KEY `idx_target` (`target_type`, `target_id`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;
```

---

## 四、Redis 数据结构设计

| Key 模式 | 类型 | 说明 | TTL |
|-----------|------|------|-----|
| `user:{id}` | Hash | 用户基本信息缓存 | 24h |
| `note:{id}` | Hash | 笔记详情缓存 | 12h |
| `note:like:{note_id}` | Set | 点赞用户集合(判断是否已赞) | 持久 |
| `note:count:{note_id}` | Hash | like/collect/comment/view | 持久 |
| `user:count:{user_id}` | Hash | 用户维度计数 | 持久 |
| `feed:following:{uid}` | ZSet | 关注时间线(score=时间戳) | 持久，裁剪1000条 |
| `feed:recommend` | ZSet | 推荐热度池(score=热度分) | 持久，定时刷新 |
| `hot:rank` | ZSet | 热搜/热榜(score=热度) | 持久，每5min重算 |
| `user:following:{uid}` | Set | 关注列表(用于判断关系) | 持久 |
| `user:blacklist:{uid}` | Set | 黑名单列表 | 持久 |
| `sms:code:{phone}` | String | 短信验证码 | 5min |
| `sms:limit:{phone}` | String | 发送频率限制 | 1min |
| `token:black:{jti}` | String | JWT 黑名单(主动登出) | 与token同期 |
| `note:view:{note_id}` | HyperLogLog | 去重浏览量估算 | 30d |
| `history:{uid}` | ZSet | 浏览历史(score=时间戳) | 持久，裁剪500条 |
| `rate:api:{uid}` | String | 接口限流计数 | 滑窗1s |
| `search:hot` | ZSet | 热搜词(score=搜索量) | 持久，每小时重算 |

---

## 五、RocketMQ Topic 设计

| Topic | Producer | Consumer 行为 |
|-------|----------|---------------|
| `note_publish` | 笔记发布接口 | 1.同步搜索索引 2.扇出至粉丝Feed 3.更新user_count |
| `note_audit` | 审核服务 | 更新笔记状态，违规则从Feed移除 |
| `interaction` | 点赞/收藏/评论接口 | 1.异步更新note_count 2.发送notification |
| `follow_event` | 关注接口 | 1.更新user_count 2.回填Feed 3.发送notification |
| `notification` | 各consumer | 写入t_notification + WebSocket推送 |
| `search_sync` | 笔记CRUD | 增量同步至Meilisearch |

### 消费幂等策略

- 所有消息携带唯一 `msg_key`（如 `like:{user_id}:{note_id}`）
- Consumer 端通过 Redis `SETNX` 或 DB 唯一键实现幂等去重
- 消费失败重试3次后进入死信队列，人工介入

---

## 六、架构设计要点

### 6.1 Feed 流方案（推拉结合）

```
发布笔记 → MQ → Fan-out Consumer
  ├─ 粉丝数 < 1000：推模式，写入每个粉丝的 feed:following:{uid} ZSet
  └─ 粉丝数 >= 1000（大V）：不推，读时拉取合并
用户刷 Feed 时：
  1. 取自己的 feed:following ZSet（已推送的）
  2. 拉取关注的大V最新笔记
  3. 合并排序，分页返回
```

### 6.2 计数方案（最终一致性）

```
用户点赞 → 写 t_like 表(幂等) → 发 MQ
                                     ↓
                              Consumer:
                              1. HINCRBY note:count:{id} like_count 1
                              2. 定时(每分钟)批量同步 Redis → MySQL t_note_count
```

### 6.3 搜索方案

```
笔记发布/修改/删除 → MQ(search_sync topic)
                         ↓
                   Search Consumer → Meilisearch Index
                   (增量更新，携带 title/content/tags/city)
用户搜索 → API → Meilisearch → 返回 note_id 列表 → 批量查缓存补全
```

### 6.4 图片上传流程

```
客户端 → 请求上传凭证(预签名URL) → 直传 MinIO
       ← presigned PUT URL
客户端上传完成 → 回调服务端确认
服务端 → 生成缩略图(可选: 异步MQ) → 记录 t_note_image
```

---

## 七、项目目录结构（建议）

```
redbook/
├── cmd/                    # 入口
│   └── server/
│       └── main.go
├── internal/
│   ├── model/             # GORM 模型
│   ├── handler/           # Gin handler（按模块分文件）
│   ├── service/           # 业务逻辑层
│   ├── repo/              # 数据访问层（MySQL + Redis）
│   ├── middleware/        # JWT鉴权、限流、日志
│   ├── mq/               # RocketMQ producer/consumer
│   └── pkg/              # 内部工具（snowflake、response封装等）
├── config/                # 配置文件
├── docs/                  # 设计文档、Swagger
├── scripts/               # SQL迁移、部署脚本
├── go.mod
└── go.sum
```

---

## 八、对比初版的改进总结

| 问题 | 初版 | 修订 |
|------|------|------|
| 表名冲突 | `like`/`comment` 为保留字 | 统一加 `t_` 前缀 |
| ID策略 | AUTO_INCREMENT | Snowflake，避免暴露数据规模 |
| 软删除 | 无 | GORM `deleted_at` 字段 |
| 收藏功能 | 无收藏夹 | 增加 `t_collect_folder` |
| 搜索 | 未涉及 | 新增 Meilisearch + MQ 同步 |
| 图片存储 | 仅存URL | 新增 MinIO + presigned上传 |
| 认证 | 未明确 | JWT双token + Redis黑名单 |
| 限流 | 未涉及 | Redis令牌桶 |
| 黑名单 | 无 | 新增 `t_blacklist` + Redis Set |
| 日志/配置 | 未涉及 | Zap + Viper |
| ID生成 | 未涉及 | Snowflake |
| 评论 | 无回复用户字段 | 增加 `reply_uid` 方便前端展示 |
