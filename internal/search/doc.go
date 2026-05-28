// Package search 搜索模块：笔记/用户/话题全文检索、搜索建议、热搜榜。
//
// 本模块不直接拥有数据库表，主要封装 Meilisearch API 调用。
//
// 数据访问：
//   - Meilisearch：笔记/用户/话题的全文检索引擎
//     - notes 索引：笔记标题 + 正文 + 标签 + 城市
//     - users 索引：用户昵称
//     - topics 索引：话题名
//   - Redis：
//     search:hot ZSet — 热搜词排行（score=搜索量，每小时重算）
//   - MQ：search_sync topic 监听笔记 CRUD 事件，增量同步至 Meilisearch
//
// 搜索流程：
//   1. API 层接收关键词
//   2. 调用 Meilisearch 获取匹配的 note_id / user_id / topic_id 列表
//   3. 批量查 MySQL（优先 Redis 缓存）补全详情
//   4. 过滤黑名单结果后返回
package search
