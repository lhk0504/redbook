# RedBook — 数据库表设计

> **设计原则**
> - 主键均使用 Snowflake BIGINT，不依赖 MySQL auto_increment
> - GORM 软删除（`deleted_at` 字段），适用于用户、笔记表
> - 计数字段独立成表，MQ 异步更新，避免热点行锁
> - 表名统一加 `t_` 前缀，避免 MySQL 保留字冲突
> - 引擎 InnoDB，字符集 utf8mb4

---

## 表清单

| 序号 | 表名 | 说明 | 软删除 |
|------|------|------|--------|
| 1 | `t_user` | 用户表 | 是 |
| 2 | `t_user_count` | 用户计数表 | 否 |
| 3 | `t_note` | 笔记表 | 是 |
| 4 | `t_note_image` | 笔记图片表 | 否 |
| 5 | `t_note_count` | 笔记计数表 | 否 |
| 6 | `t_tag` | 标签表 | 否 |
| 7 | `t_note_tag` | 笔记-标签关联表 | 否 |
| 8 | `t_topic` | 话题表 | 否 |
| 9 | `t_note_topic` | 笔记-话题关联表 | 否 |
| 10 | `t_like` | 点赞表 | 否 |
| 11 | `t_collect_folder` | 收藏夹表 | 否 |
| 12 | `t_collect` | 收藏表 | 否 |
| 13 | `t_comment` | 评论表（楼中楼） | 否（有 status 字段） |
| 14 | `t_follow` | 关注表 | 否 |
| 15 | `t_blacklist` | 黑名单表 | 否 |
| 16 | `t_notification` | 通知表 | 否 |
| 17 | `t_report` | 举报表 | 否 |
| 18 | `t_count_log` | 计数变更日志表 | 否 |

---

## 表结构详细设计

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
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COMMENT='用户表';
```

- `id`：Snowflake 生成，内部关联用
- `uid`：对外展示的小红书号，注册时随机生成
- `password`：bcrypt 加密存储
- `deleted_at`：GORM 软删除，注销用户时写入

---

### 3.2 用户计数表 `t_user_count`

```sql
CREATE TABLE `t_user_count` (
  `user_id`         BIGINT       NOT NULL COMMENT '用户ID',
  `note_count`      INT UNSIGNED NOT NULL DEFAULT 0 COMMENT '发布笔记数',
  `follower_count`  INT UNSIGNED NOT NULL DEFAULT 0 COMMENT '粉丝数',
  `following_count` INT UNSIGNED NOT NULL DEFAULT 0 COMMENT '关注数',
  `liked_count`     INT UNSIGNED NOT NULL DEFAULT 0 COMMENT '获赞总数',
  `collected_count` INT UNSIGNED NOT NULL DEFAULT 0 COMMENT '被收藏总数',
  `updated_at`      DATETIME     NOT NULL DEFAULT CURRENT_TIMESTAMP ON UPDATE CURRENT_TIMESTAMP,
  PRIMARY KEY (`user_id`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COMMENT='用户计数表';
```

- 与 `t_user` 一对一，用户注册时通过 MQ 异步创建
- 计数更新通过 MQ Consumer 异步执行，避免 UPDATE 行锁
- 读取时优先查 Redis `user:count:{user_id}` Hash，miss 后回源 MySQL

---

### 3.3 笔记表 `t_note`

```sql
CREATE TABLE `t_note` (
  `id`         BIGINT       NOT NULL COMMENT 'Snowflake ID',
  `user_id`    BIGINT       NOT NULL COMMENT '作者ID',
  `title`      VARCHAR(128) NOT NULL DEFAULT '' COMMENT '标题',
  `content`    TEXT         NOT NULL COMMENT '正文',
  `type`       TINYINT      NOT NULL DEFAULT 1 COMMENT '1图文 2视频',
  `status`     TINYINT      NOT NULL DEFAULT 0 COMMENT '0草稿 1审核中 2已发布 3违规',
  `visibility` TINYINT      NOT NULL DEFAULT 1 COMMENT '1公开 2仅自己',
  `longitude`  DECIMAL(10,7) DEFAULT NULL COMMENT '经度',
  `latitude`   DECIMAL(10,7) DEFAULT NULL COMMENT '纬度',
  `city`       VARCHAR(64)  NOT NULL DEFAULT '' COMMENT '所在城市',
  `created_at` DATETIME     NOT NULL DEFAULT CURRENT_TIMESTAMP,
  `updated_at` DATETIME     NOT NULL DEFAULT CURRENT_TIMESTAMP ON UPDATE CURRENT_TIMESTAMP,
  `deleted_at` DATETIME     DEFAULT NULL,
  PRIMARY KEY (`id`),
  KEY `idx_user_status` (`user_id`, `status`, `created_at`),
  KEY `idx_city_created` (`city`, `created_at`),
  KEY `idx_status_created` (`status`, `created_at`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COMMENT='笔记表';
```

- `status`：0=草稿、1=审核中、2=已发布、3=违规
- `idx_user_status`：查询某用户的笔记列表（如个人主页）
- `idx_city_created`：同城 Feed 查询
- `idx_status_created`：管理员按审核状态查询笔记（待审队列）

---

### 3.4 笔记图片表 `t_note_image`

```sql
CREATE TABLE `t_note_image` (
  `id`         BIGINT           NOT NULL COMMENT 'Snowflake ID',
  `note_id`    BIGINT           NOT NULL COMMENT '笔记ID',
  `object_key` VARCHAR(512)     NOT NULL COMMENT 'MinIO object key',
  `width`      INT UNSIGNED     NOT NULL DEFAULT 0 COMMENT '图片宽度',
  `height`     INT UNSIGNED     NOT NULL DEFAULT 0 COMMENT '图片高度',
  `sort`       SMALLINT UNSIGNED NOT NULL DEFAULT 0 COMMENT '排序',
  PRIMARY KEY (`id`),
  KEY `idx_note` (`note_id`, `sort`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COMMENT='笔记图片表';
```

- `object_key`：MinIO 存储的 object key（非完整 URL），前端拼接 MinIO endpoint 获取实际图片
- `sort`：图片在正文中的展示顺序

---

### 3.5 笔记计数表 `t_note_count`

```sql
CREATE TABLE `t_note_count` (
  `note_id`       BIGINT           NOT NULL COMMENT '笔记ID',
  `like_count`    INT UNSIGNED     NOT NULL DEFAULT 0 COMMENT '点赞数',
  `collect_count` INT UNSIGNED     NOT NULL DEFAULT 0 COMMENT '收藏数',
  `comment_count` INT UNSIGNED     NOT NULL DEFAULT 0 COMMENT '评论数',
  `share_count`   INT UNSIGNED     NOT NULL DEFAULT 0 COMMENT '转发数',
  `view_count`    BIGINT UNSIGNED  NOT NULL DEFAULT 0 COMMENT '浏览数',
  `updated_at`    DATETIME         NOT NULL DEFAULT CURRENT_TIMESTAMP ON UPDATE CURRENT_TIMESTAMP,
  PRIMARY KEY (`note_id`),
  KEY `idx_updated_at` (`updated_at`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COMMENT='笔记计数表';
```

- 计数主数据源是 Redis，每分钟定时从 `t_count_log` 批量同步到 MySQL
- `idx_updated_at`：用于定时同步任务的增量查询

---

### 3.6 标签表 `t_tag`

```sql
CREATE TABLE `t_tag` (
  `id`         BIGINT      NOT NULL COMMENT 'Snowflake ID',
  `name`       VARCHAR(32) NOT NULL COMMENT '标签名',
  `note_count` INT UNSIGNED NOT NULL DEFAULT 0 COMMENT '关联笔记数',
  `created_at` DATETIME    NOT NULL DEFAULT CURRENT_TIMESTAMP,
  PRIMARY KEY (`id`),
  UNIQUE KEY `uk_name` (`name`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COMMENT='标签表';
```

- 发笔记时若带有标签，自动查找或创建标签记录

---

### 3.7 笔记-标签关联表 `t_note_tag`

```sql
CREATE TABLE `t_note_tag` (
  `id`      BIGINT NOT NULL COMMENT 'Snowflake ID',
  `note_id` BIGINT NOT NULL COMMENT '笔记ID',
  `tag_id`  BIGINT NOT NULL COMMENT '标签ID',
  PRIMARY KEY (`id`),
  UNIQUE KEY `uk_note_tag` (`note_id`, `tag_id`),
  KEY `idx_tag` (`tag_id`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COMMENT='笔记-标签关联表';
```

---

### 3.8 话题表 `t_topic`

```sql
CREATE TABLE `t_topic` (
  `id`         BIGINT       NOT NULL COMMENT 'Snowflake ID',
  `name`       VARCHAR(64)  NOT NULL COMMENT '话题名',
  `cover`      VARCHAR(512) NOT NULL DEFAULT '' COMMENT '话题封面',
  `note_count` INT UNSIGNED NOT NULL DEFAULT 0 COMMENT '相关笔记数',
  `status`     TINYINT      NOT NULL DEFAULT 1 COMMENT '1正常 2隐藏',
  `created_at` DATETIME     NOT NULL DEFAULT CURRENT_TIMESTAMP,
  PRIMARY KEY (`id`),
  UNIQUE KEY `uk_name` (`name`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COMMENT='话题表';
```

- `note_count` 由 `note_publish` Consumer 异步更新

---

### 3.9 笔记-话题关联表 `t_note_topic`

```sql
CREATE TABLE `t_note_topic` (
  `id`       BIGINT NOT NULL COMMENT 'Snowflake ID',
  `note_id`  BIGINT NOT NULL COMMENT '笔记ID',
  `topic_id` BIGINT NOT NULL COMMENT '话题ID',
  PRIMARY KEY (`id`),
  UNIQUE KEY `uk_note_topic` (`note_id`, `topic_id`),
  KEY `idx_topic` (`topic_id`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COMMENT='笔记-话题关联表';
```

---

### 3.10 点赞表 `t_like`

```sql
CREATE TABLE `t_like` (
  `id`         BIGINT   NOT NULL COMMENT 'Snowflake ID',
  `user_id`    BIGINT   NOT NULL COMMENT '用户ID',
  `note_id`    BIGINT   NOT NULL COMMENT '笔记ID',
  `created_at` DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
  PRIMARY KEY (`id`),
  UNIQUE KEY `uk_user_note` (`user_id`, `note_id`),
  KEY `idx_note` (`note_id`, `created_at`),
  KEY `idx_user` (`user_id`, `created_at`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COMMENT='点赞表';
```

- `uk_user_note`：保证同一用户对同一笔记只能点赞一次（幂等）
- `idx_note`：查询某笔记的点赞用户列表
- `idx_user`：查询某用户点赞过的笔记列表

---

### 3.11 收藏夹表 `t_collect_folder`

```sql
CREATE TABLE `t_collect_folder` (
  `id`         BIGINT       NOT NULL COMMENT 'Snowflake ID',
  `user_id`    BIGINT       NOT NULL COMMENT '用户ID',
  `name`       VARCHAR(64)  NOT NULL DEFAULT '默认收藏夹' COMMENT '收藏夹名称',
  `is_public`  TINYINT      NOT NULL DEFAULT 1 COMMENT '1公开 0私密',
  `count`      INT UNSIGNED NOT NULL DEFAULT 0 COMMENT '收藏数',
  `created_at` DATETIME     NOT NULL DEFAULT CURRENT_TIMESTAMP,
  PRIMARY KEY (`id`),
  KEY `idx_user` (`user_id`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COMMENT='收藏夹表';
```

- 用户注册时通过 MQ 自动创建默认收藏夹
- `count`：收藏夹内笔记数量，收藏/取消收藏时同步更新

---

### 3.12 收藏表 `t_collect`

```sql
CREATE TABLE `t_collect` (
  `id`         BIGINT   NOT NULL COMMENT 'Snowflake ID',
  `user_id`    BIGINT   NOT NULL COMMENT '用户ID',
  `note_id`    BIGINT   NOT NULL COMMENT '笔记ID',
  `folder_id`  BIGINT   NOT NULL DEFAULT 0 COMMENT '所属收藏夹ID',
  `created_at` DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
  PRIMARY KEY (`id`),
  UNIQUE KEY `uk_user_note` (`user_id`, `note_id`),
  KEY `idx_folder` (`folder_id`, `created_at`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COMMENT='收藏表';
```

- 同一用户对同一笔记只能收藏一次（`uk_user_note`），若需移到不同收藏夹则更新 `folder_id`
- `folder_id` 为 0 时表示默认收藏夹（关联 `t_collect_folder` 表中对应记录）

---

### 3.13 评论表 `t_comment`

```sql
CREATE TABLE `t_comment` (
  `id`         BIGINT        NOT NULL COMMENT 'Snowflake ID',
  `note_id`    BIGINT        NOT NULL COMMENT '笔记ID',
  `user_id`    BIGINT        NOT NULL COMMENT '评论者ID',
  `parent_id`  BIGINT        NOT NULL DEFAULT 0 COMMENT '根评论ID，0=顶级评论',
  `reply_to`   BIGINT        NOT NULL DEFAULT 0 COMMENT '回复目标评论ID',
  `reply_uid`  BIGINT        NOT NULL DEFAULT 0 COMMENT '回复目标用户ID',
  `content`    VARCHAR(1000) NOT NULL COMMENT '评论内容',
  `status`     TINYINT       NOT NULL DEFAULT 1 COMMENT '1正常 2删除',
  `created_at` DATETIME      NOT NULL DEFAULT CURRENT_TIMESTAMP,
  PRIMARY KEY (`id`),
  KEY `idx_note_parent` (`note_id`, `parent_id`, `created_at`),
  KEY `idx_user` (`user_id`, `created_at`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COMMENT='评论表';
```

- 楼中楼模式：
  - 一级评论：`parent_id=0`，`reply_to=0`，`reply_uid=0`
  - 回复一级评论：`parent_id` = 被回复的根评论 ID，`reply_to` = 被回复的评论 ID，`reply_uid` = 被回复的用户 ID
- 删除为软删除（`status=2`），评论内容仍保留
- 暂不支持评论点赞

---

### 3.14 关注表 `t_follow`

```sql
CREATE TABLE `t_follow` (
  `id`          BIGINT   NOT NULL COMMENT 'Snowflake ID',
  `user_id`     BIGINT   NOT NULL COMMENT '关注者ID',
  `followed_id` BIGINT   NOT NULL COMMENT '被关注者ID',
  `created_at`  DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
  PRIMARY KEY (`id`),
  UNIQUE KEY `uk_user_followed` (`user_id`, `followed_id`),
  KEY `idx_followed` (`followed_id`, `created_at`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COMMENT='关注表';
```

- `uk_user_followed`：保证幂等，同一用户不能重复关注
- `idx_followed`：查询某用户的粉丝列表

---

### 3.15 黑名单表 `t_blacklist`

```sql
CREATE TABLE `t_blacklist` (
  `id`          BIGINT   NOT NULL COMMENT 'Snowflake ID',
  `user_id`     BIGINT   NOT NULL COMMENT '拉黑者ID',
  `blocked_id`  BIGINT   NOT NULL COMMENT '被拉黑者ID',
  `created_at`  DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
  PRIMARY KEY (`id`),
  UNIQUE KEY `uk_user_blocked` (`user_id`, `blocked_id`),
  KEY `idx_blocked` (`blocked_id`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COMMENT='黑名单表';
```

- Redis 中对应维护 `user:blacklist:{uid}` Set，Feed 查询时快速过滤

---

### 3.16 通知表 `t_notification`

```sql
CREATE TABLE `t_notification` (
  `id`          BIGINT       NOT NULL COMMENT 'Snowflake ID',
  `user_id`     BIGINT       NOT NULL COMMENT '接收者ID',
  `sender_id`   BIGINT       NOT NULL DEFAULT 0 COMMENT '触发者ID，0=系统',
  `type`        TINYINT      NOT NULL COMMENT '1点赞 2收藏 3评论 4关注 5系统',
  `target_type` TINYINT      NOT NULL DEFAULT 0 COMMENT '1笔记 2评论',
  `target_id`   BIGINT       NOT NULL DEFAULT 0 COMMENT '目标ID',
  `content`     VARCHAR(255) NOT NULL DEFAULT '' COMMENT '通知摘要',
  `is_read`     TINYINT      NOT NULL DEFAULT 0 COMMENT '0未读 1已读',
  `created_at`  DATETIME     NOT NULL DEFAULT CURRENT_TIMESTAMP,
  `updated_at`  DATETIME     NOT NULL DEFAULT CURRENT_TIMESTAMP ON UPDATE CURRENT_TIMESTAMP,
  PRIMARY KEY (`id`),
  KEY `idx_user_read` (`user_id`, `is_read`, `created_at`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COMMENT='通知表';
```

- 由 `notification` MQ Consumer 异步写入
- `updated_at`：记录已读标记的更新时间
- Redis 中额外维护 `user:unread:{uid}` Hash 用于快速获取未读计数

---

### 3.17 举报表 `t_report`

```sql
CREATE TABLE `t_report` (
  `id`          BIGINT       NOT NULL COMMENT 'Snowflake ID',
  `user_id`     BIGINT       NOT NULL COMMENT '举报人ID',
  `target_type` TINYINT      NOT NULL COMMENT '1笔记 2评论 3用户',
  `target_id`   BIGINT       NOT NULL COMMENT '被举报目标ID',
  `reason`      TINYINT      NOT NULL COMMENT '1垃圾广告 2色情 3违法 4其他',
  `description` VARCHAR(500) NOT NULL DEFAULT '' COMMENT '详细描述',
  `status`      TINYINT      NOT NULL DEFAULT 0 COMMENT '0待处理 1已处理 2已驳回',
  `created_at`  DATETIME     NOT NULL DEFAULT CURRENT_TIMESTAMP,
  PRIMARY KEY (`id`),
  KEY `idx_status` (`status`, `created_at`),
  KEY `idx_target` (`target_type`, `target_id`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COMMENT='举报表';
```

- `idx_status`：管理员按处理状态查询举报队列
- `idx_target`：查询某笔记/评论/用户收到的所有举报

---

### 3.18 计数变更日志表 `t_count_log`

```sql
CREATE TABLE `t_count_log` (
  `id`         BIGINT           NOT NULL COMMENT 'Snowflake ID',
  `note_id`    BIGINT           NOT NULL COMMENT '笔记ID',
  `field`      VARCHAR(32)      NOT NULL COMMENT '变更字段 like_count/collect_count/comment_count/share_count/view_count',
  `delta`      INT              NOT NULL COMMENT '变化量 +1或-1',
  `status`     TINYINT          NOT NULL DEFAULT 0 COMMENT '0未同步 1已同步',
  `created_at` DATETIME         NOT NULL DEFAULT CURRENT_TIMESTAMP,
  PRIMARY KEY (`id`),
  KEY `idx_status_created` (`status`, `created_at`),
  KEY `idx_note` (`note_id`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COMMENT='计数变更日志表';
```

- 由 Count Log Consumer 在每次互动操作时写入
- 定时任务（每分钟）查 `status=0` 的记录，批量合并后 UPDATE `t_note_count`，完成后将 log 标记为 `status=1`
- 用于 Redis 计数丢失后的数据恢复：从 DB 重放未同步的日志

---

## ER 关系图

```
t_user  1──1  t_user_count
t_user  1──N  t_note
t_user  1──N  t_like
t_user  1──N  t_collect_folder
t_user  1──N  t_collect
t_user  1──N  t_comment
t_user  1──N  t_notification
t_user  N──N  t_user  (via t_follow)
t_user  N──N  t_user  (via t_blacklist)

t_note  1──N  t_note_image
t_note  1──1  t_note_count
t_note  1──N  t_like
t_note  1──N  t_collect
t_note  1──N  t_comment
t_note  N──N  t_tag    (via t_note_tag)
t_note  N──N  t_topic  (via t_note_topic)
t_note  1──N  t_count_log
```
