# RedBook — 数据库设计

## 设计原则

- 主键统一使用 Snowflake BIGINT，不依赖 auto_increment
- 计数独立成表，MQ 异步更新，避免热点行锁
- 表名加 `t_` 前缀，避免 MySQL 保留字冲突
- 引擎 InnoDB，字符集 utf8mb4

---

## 表清单

| 序号 | 表名 | 说明 | 软删除 |
|------|------|------|--------|
| 1 | `t_user` | 用户表 | deleted_at |
| 2 | `t_user_count` | 用户计数表 | — |
| 3 | `t_note` | 笔记表 | deleted_at |
| 4 | `t_note_count` | 笔记计数表 | — |
| 5 | `t_topic` | 话题表 | — |
| 6 | `t_note_topic` | 笔记-话题关联表 | — |
| 7 | `t_like` | 点赞表 | is_deleted |
| 8 | `t_collect_folder` | 收藏夹表 | — |
| 9 | `t_collect` | 收藏表 | — |
| 10 | `t_comment` | 评论表 | status 字段 |
| 11 | `t_follow` | 关注表 | — |
| 12 | `t_blacklist` | 黑名单表 | — |
| 13 | `t_notification` | 通知表 | — |
| 14 | `t_report` | 举报表 | — |
| 15 | `t_count_log` | 计数变更日志表 | — |
| 16 | `t_local_message` | 本地消息表 | — |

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
t_note  N──N  t_topic  (via t_note_topic)
t_note  1──N  t_count_log
```

---

## 各表详细设计

详见 `scripts/schema.sql`。

---

## 关键索引说明

| 表 | 索引 | 用途 |
|----|------|------|
| `t_user` | `uk_phone` | 手机号唯一，登录查询 |
| `t_user` | `uk_uid` | 小红书号唯一 |
| `t_note` | `idx_user_status` | 用户笔记列表（个人主页） |
| `t_note` | `idx_city_created` | 同城 Feed |
| `t_like` | `uk_user_note(uid, nid, is_deleted)` | 幂等 + 支持软删除后重新点赞 |
| `t_follow` | `uk_user_followed` | 关注幂等 |
| `t_local_message` | `idx_status_retry` | Worker 轮询待发送消息 |
