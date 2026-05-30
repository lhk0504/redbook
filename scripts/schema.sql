-- =====================================================
-- RedBook 数据库建表 DDL
-- MySQL 8.0+ / InnoDB / utf8mb4
-- =====================================================

CREATE DATABASE IF NOT EXISTS `redbook` DEFAULT CHARACTER SET utf8mb4 COLLATE utf8mb4_unicode_ci;
USE `redbook`;

-- -----------------------------------------------------
-- 1. 用户表
-- -----------------------------------------------------
CREATE TABLE `t_user` (
  `id`         BIGINT       NOT NULL COMMENT 'Snowflake ID',
  `uid`        VARCHAR(32)  NOT NULL COMMENT '小红书号',
  `nickname`   VARCHAR(64)  NOT NULL DEFAULT '' COMMENT '昵称',
  `avatar`     VARCHAR(512) NOT NULL DEFAULT '' COMMENT '头像',
  `gender`     TINYINT      NOT NULL DEFAULT 0 COMMENT '0未知 1男 2女',
  `birthday`   DATE         DEFAULT NULL COMMENT '生日',
  `bio`        VARCHAR(255) NOT NULL DEFAULT '' COMMENT '个人简介',
  `phone`      VARCHAR(20)  NOT NULL DEFAULT '' COMMENT '手机号',
  `password`   VARCHAR(128) NOT NULL DEFAULT '' COMMENT 'bcrypt加密密码',
  `status`     TINYINT      NOT NULL DEFAULT 1 COMMENT '1正常 2禁用 3注销',
  `created_at` DATETIME     NOT NULL DEFAULT CURRENT_TIMESTAMP,
  `updated_at` DATETIME     NOT NULL DEFAULT CURRENT_TIMESTAMP ON UPDATE CURRENT_TIMESTAMP,
  `deleted_at` DATETIME     DEFAULT NULL,
  PRIMARY KEY (`id`),
  UNIQUE KEY `uk_uid` (`uid`),
  UNIQUE KEY `uk_phone` (`phone`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci COMMENT='用户表';

-- -----------------------------------------------------
-- 2. 用户计数表
-- -----------------------------------------------------
CREATE TABLE `t_user_count` (
  `user_id`         BIGINT       NOT NULL COMMENT '用户ID',
  `note_count`      INT UNSIGNED NOT NULL DEFAULT 0 COMMENT '发布笔记数',
  `follower_count`  INT UNSIGNED NOT NULL DEFAULT 0 COMMENT '粉丝数',
  `following_count` INT UNSIGNED NOT NULL DEFAULT 0 COMMENT '关注数',
  `liked_count`     INT UNSIGNED NOT NULL DEFAULT 0 COMMENT '获赞总数',
  `collected_count` INT UNSIGNED NOT NULL DEFAULT 0 COMMENT '被收藏总数',
  `updated_at`      DATETIME     NOT NULL DEFAULT CURRENT_TIMESTAMP ON UPDATE CURRENT_TIMESTAMP,
  PRIMARY KEY (`user_id`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci COMMENT='用户计数表';

-- -----------------------------------------------------
-- 3. 笔记表
-- -----------------------------------------------------
CREATE TABLE `t_note` (
  `id`         BIGINT       NOT NULL COMMENT 'Snowflake ID',
  `user_id`    BIGINT       NOT NULL COMMENT '作者ID',
  `title`      VARCHAR(128) NOT NULL DEFAULT '' COMMENT '标题',
  `content`    TEXT         NOT NULL COMMENT '正文',
  `images`     JSON         DEFAULT NULL COMMENT '图片列表（JSON 数组，最多 9 张）',
  `tags`       JSON         DEFAULT NULL COMMENT '标签列表（JSON 字符串数组）',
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
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci COMMENT='笔记表';

-- -----------------------------------------------------
-- 4. 笔记计数表
-- -----------------------------------------------------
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
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci COMMENT='笔记计数表';

-- -----------------------------------------------------
-- 5. 话题表
-- -----------------------------------------------------
CREATE TABLE `t_topic` (
  `id`         BIGINT       NOT NULL COMMENT 'Snowflake ID',
  `name`       VARCHAR(64)  NOT NULL COMMENT '话题名',
  `cover`      VARCHAR(512) NOT NULL DEFAULT '' COMMENT '话题封面',
  `note_count` INT UNSIGNED NOT NULL DEFAULT 0 COMMENT '相关笔记数',
  `status`     TINYINT      NOT NULL DEFAULT 1 COMMENT '1正常 2隐藏',
  `created_at` DATETIME     NOT NULL DEFAULT CURRENT_TIMESTAMP,
  PRIMARY KEY (`id`),
  UNIQUE KEY `uk_name` (`name`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci COMMENT='话题表';

-- -----------------------------------------------------
-- 9. 笔记-话题关联表
-- -----------------------------------------------------
CREATE TABLE `t_note_topic` (
  `id`       BIGINT NOT NULL COMMENT 'Snowflake ID',
  `note_id`  BIGINT NOT NULL COMMENT '笔记ID',
  `topic_id` BIGINT NOT NULL COMMENT '话题ID',
  PRIMARY KEY (`id`),
  UNIQUE KEY `uk_note_topic` (`note_id`, `topic_id`),
  KEY `idx_topic` (`topic_id`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci COMMENT='笔记-话题关联表';

-- -----------------------------------------------------
-- 10. 点赞表（逻辑删除）
-- -----------------------------------------------------
CREATE TABLE `t_like` (
  `id`         BIGINT   NOT NULL COMMENT 'Snowflake ID',
  `user_id`    BIGINT   NOT NULL COMMENT '用户ID',
  `note_id`    BIGINT   NOT NULL COMMENT '笔记ID',
  `is_deleted` TINYINT  NOT NULL DEFAULT 0 COMMENT '0正常 1已取消',
  `created_at` DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
  `updated_at` DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP ON UPDATE CURRENT_TIMESTAMP,
  PRIMARY KEY (`id`),
  UNIQUE KEY `uk_user_note` (`user_id`, `note_id`, `is_deleted`),
  KEY `idx_note` (`note_id`, `created_at`),
  KEY `idx_user` (`user_id`, `created_at`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci COMMENT='点赞表（逻辑删除）';

-- -----------------------------------------------------
-- 11. 收藏夹表
-- -----------------------------------------------------
CREATE TABLE `t_collect_folder` (
  `id`         BIGINT       NOT NULL COMMENT 'Snowflake ID',
  `user_id`    BIGINT       NOT NULL COMMENT '用户ID',
  `name`       VARCHAR(64)  NOT NULL DEFAULT '默认收藏夹' COMMENT '收藏夹名称',
  `is_public`  TINYINT      NOT NULL DEFAULT 1 COMMENT '1公开 0私密',
  `count`      INT UNSIGNED NOT NULL DEFAULT 0 COMMENT '收藏数',
  `created_at` DATETIME     NOT NULL DEFAULT CURRENT_TIMESTAMP,
  PRIMARY KEY (`id`),
  KEY `idx_user` (`user_id`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci COMMENT='收藏夹表';

-- -----------------------------------------------------
-- 12. 收藏表
-- -----------------------------------------------------
CREATE TABLE `t_collect` (
  `id`         BIGINT   NOT NULL COMMENT 'Snowflake ID',
  `user_id`    BIGINT   NOT NULL COMMENT '用户ID',
  `note_id`    BIGINT   NOT NULL COMMENT '笔记ID',
  `folder_id`  BIGINT   NOT NULL DEFAULT 0 COMMENT '所属收藏夹ID',
  `created_at` DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
  PRIMARY KEY (`id`),
  UNIQUE KEY `uk_user_note` (`user_id`, `note_id`),
  KEY `idx_folder` (`folder_id`, `created_at`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci COMMENT='收藏表';

-- -----------------------------------------------------
-- 13. 评论表（楼中楼）
-- -----------------------------------------------------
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
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci COMMENT='评论表';

-- -----------------------------------------------------
-- 14. 关注表（逻辑删除）
-- -----------------------------------------------------
CREATE TABLE `t_follow` (
  `id`          BIGINT   NOT NULL COMMENT 'Snowflake ID',
  `user_id`     BIGINT   NOT NULL COMMENT '关注者ID',
  `followed_id` BIGINT   NOT NULL COMMENT '被关注者ID',
  `is_deleted`  TINYINT  NOT NULL DEFAULT 0 COMMENT '0正常 1已取关',
  `created_at`  DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
  `updated_at`  DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP ON UPDATE CURRENT_TIMESTAMP,
  PRIMARY KEY (`id`),
  UNIQUE KEY `uk_user_followed` (`user_id`, `followed_id`, `is_deleted`),
  KEY `idx_followed` (`followed_id`, `created_at`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci COMMENT='关注表（逻辑删除）';

-- -----------------------------------------------------
-- 15. 黑名单表（逻辑删除）
-- -----------------------------------------------------
CREATE TABLE `t_blacklist` (
  `id`          BIGINT   NOT NULL COMMENT 'Snowflake ID',
  `user_id`     BIGINT   NOT NULL COMMENT '拉黑者ID',
  `blocked_id`  BIGINT   NOT NULL COMMENT '被拉黑者ID',
  `is_deleted`  TINYINT  NOT NULL DEFAULT 0 COMMENT '0正常 1已解除',
  `created_at`  DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
  `updated_at`  DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP ON UPDATE CURRENT_TIMESTAMP,
  PRIMARY KEY (`id`),
  UNIQUE KEY `uk_user_blocked` (`user_id`, `blocked_id`, `is_deleted`),
  KEY `idx_blocked` (`blocked_id`, `created_at`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci COMMENT='黑名单表（逻辑删除）';

-- -----------------------------------------------------
-- 16. 通知表
-- -----------------------------------------------------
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
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci COMMENT='通知表';

-- -----------------------------------------------------
-- 17. 举报表
-- -----------------------------------------------------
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
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci COMMENT='举报表';

-- -----------------------------------------------------
-- 18. 计数变更日志表
-- -----------------------------------------------------
CREATE TABLE `t_count_log` (
  `id`         BIGINT      NOT NULL COMMENT 'Snowflake ID',
  `note_id`    BIGINT      NOT NULL COMMENT '笔记ID',
  `field`      VARCHAR(32) NOT NULL COMMENT '变更字段 like_count/collect_count/comment_count/share_count/view_count',
  `delta`      INT         NOT NULL COMMENT '变化量 +1或-1',
  `status`     TINYINT     NOT NULL DEFAULT 0 COMMENT '0未同步 1已同步',
  `created_at` DATETIME    NOT NULL DEFAULT CURRENT_TIMESTAMP,
  PRIMARY KEY (`id`),
  KEY `idx_status_created` (`status`, `created_at`),
  KEY `idx_note` (`note_id`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci COMMENT='计数变更日志表';

-- -----------------------------------------------------
-- 19. 本地消息表（Outbox Pattern）
-- -----------------------------------------------------
CREATE TABLE `t_local_message` (
  `id`            BIGINT       NOT NULL COMMENT 'Snowflake ID',
  `topic`         VARCHAR(64)  NOT NULL COMMENT '目标 MQ topic',
  `key`           VARCHAR(128) NOT NULL COMMENT '消息 key（分区有序 + 幂等去重）',
  `payload`       TEXT         NOT NULL COMMENT '消息体 JSON',
  `status`        TINYINT      NOT NULL DEFAULT 0 COMMENT '0待发送 1已发送 2失败',
  `retry_count`   INT          NOT NULL DEFAULT 0 COMMENT '已重试次数',
  `max_retries`   INT          NOT NULL DEFAULT 3 COMMENT '最大重试次数',
  `next_retry_at` DATETIME     NOT NULL COMMENT '下次重试时间',
  `created_at`    DATETIME     NOT NULL DEFAULT CURRENT_TIMESTAMP,
  `updated_at`    DATETIME     NOT NULL DEFAULT CURRENT_TIMESTAMP ON UPDATE CURRENT_TIMESTAMP,
  `sent_at`       DATETIME     DEFAULT NULL COMMENT '发送成功时间',
  PRIMARY KEY (`id`),
  KEY `idx_status_retry` (`status`, `next_retry_at`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci COMMENT='本地消息表（Outbox Pattern）';
