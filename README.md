# RedBook - 仿小红书分布式图文社交系统

一个基于 Go 语言开发的分布式图文社交系统，采用微服务架构设计思想，支持高并发、高可用、高可靠性。

## 技术栈

| 组件 | 技术 | 用途 |
|------|------|------|
| Web 框架 | Gin | HTTP 路由、中间件 |
| ORM | GORM | MySQL 数据库操作 |
| 数据库 | MySQL 8.0 | 持久化存储 |
| 缓存 | Redis 7 | 热数据缓存、分布式锁、计数器 |
| 文档数据库 | MongoDB | 评论存储（楼中楼结构） |
| 消息队列 | RocketMQ | 异步解耦、最终一致性 |
| 搜索引擎 | Meilisearch | 全文检索（待接入） |
| 对象存储 | MinIO | 图片/视频存储（待接入） |
| 认证 | JWT | 双 Token 无感刷新 |
| ID 生成 | Snowflake + Redis INCR | 分布式唯一 ID |
| 日志 | Zap | 结构化日志 |
| 配置 | Viper | 多环境配置管理 |

## 项目结构

```
redbook/
├── cmd/server/              # 应用入口
│   └── main.go
├── config/                  # 配置文件
│   ├── config.go
│   └── config.dev.yaml
├── docs/                    # 文档
│   ├── api.md              # API 接口文档
│   ├── design.md           # 系统设计文档
│   └── modules.md          # 模块说明
├── internal/                # 核心业务代码
│   ├── audit/              # 审核模块
│   ├── comment/            # 评论模块（MongoDB）
│   ├── feed/               # Feed 流模块
│   ├── http/               # 路由注册
│   ├── interaction/        # 互动模块（点赞）
│   ├── middleware/          # 中间件（认证、日志、限流）
│   ├── mq/                 # 消息队列（生产者、消费者）
│   ├── note/               # 笔记模块
│   ├── notification/       # 通知模块（SSE）
│   ├── search/             # 搜索模块
│   ├── social/             # 社交模块（关注、拉黑）
│   ├── topic/              # 话题模块
│   ├── upload/             # 上传模块
│   └── user/               # 用户模块
├── scripts/                 # 脚本
│   ├── lua/                # Redis Lua 脚本
│   └── schema.sql          # 数据库建表语句
├── go.mod
└── go.sum
```

## 核心功能

### 已实现

- **用户模块**：注册、登录、JWT 双 Token 无感刷新、个人主页、编辑资料
- **笔记模块**：发布图文笔记、草稿箱、笔记详情、用户笔记列表
- **互动模块**：点赞/取消点赞（Redis Lua 原子操作）、点赞列表
- **社交模块**：关注/取关、关注状态、关注列表、粉丝列表、拉黑/解除
- **评论模块**：楼中楼评论（MongoDB 存储）、评论列表、子评论列表
- **Feed 模块**：发现页（冷热分离）、热榜
- **通知模块**：SSE 实时推送、未读计数、一键已读
- **上传模块**：图片上传（本地存储）

### 待实现

- 搜索模块（Meilisearch 全文检索）
- 审核模块（敏感词过滤、举报）
- 话题模块
- 收藏模块

## 快速开始

### 环境要求

- Go 1.21+
- MySQL 8.0
- Redis 7
- MongoDB 7
- RocketMQ 5.x

### 启动步骤

```bash
# 1. 克隆项目
git clone <repository-url>
cd redbook

# 2. 安装依赖
go mod tidy

# 3. 启动基础设施
docker run -d --name mysql8 -p 13306:3306 -e MYSQL_ROOT_PASSWORD=123456 mysql:8.0
docker run -d --name myredis -p 16379:6379 redis/redis-stack-server
docker run -d --name mongodb -p 27017:27017 mongo:latest

# 4. 初始化数据库
docker exec mysql8 mysql -u root -p123456 -e "CREATE DATABASE redbook"
docker exec -i mysql8 mysql -u root -p123456 redbook < scripts/schema.sql

# 5. 启动 RocketMQ
docker run -d --name rmqnamesrv -p 9876:9876 apache/rocketmq:5.3.1 sh mqnamesrv
docker run -d --name rmqbroker -p 10911:10911 apache/rocketmq:5.3.1 sh mqbroker

# 6. 创建 RocketMQ Topic
docker exec rmqnamesrv /home/rocketmq/rocketmq-5.3.1/bin/mqadmin updateTopic -n localhost:9876 -c DefaultCluster -t note_publish
docker exec rmqnamesrv /home/rocketmq/rocketmq-5.3.1/bin/mqadmin updateTopic -n localhost:9876 -c DefaultCluster -t redbook-interaction_like
docker exec rmqnamesrv /home/rocketmq/rocketmq-5.3.1/bin/mqadmin updateTopic -n localhost:9876 -c DefaultCluster -t redbook-social_follow
docker exec rmqnamesrv /home/rocketmq/rocketmq-5.3.1/bin/mqadmin updateTopic -n localhost:9876 -c DefaultCluster -t redbook-interaction_comment

# 7. 启动服务
go run cmd/server/main.go
```

### 配置说明

配置文件位于 `config/config.dev.yaml`，主要配置项：

```yaml
server:
  port: 8080
  mode: debug

mysql:
  host: 127.0.0.1
  port: 13306
  user: root
  password: "123456"
  database: redbook

redis:
  host: 127.0.0.1
  port: 16379
  password: 123456

mongodb:
  uri: mongodb://localhost:27017
  database: redbook

jwt:
  access_secret: "your-access-secret"
  refresh_secret: "your-refresh-secret"
  access_expire: 30
  refresh_expire: 10080
```

## API 接口

### 用户模块

| 方法 | 路径 | 说明 | 认证 |
|------|------|------|------|
| POST | `/api/user/register` | 用户注册 | 否 |
| POST | `/api/user/login` | 用户登录 | 否 |
| POST | `/api/user/refresh` | 刷新 Token | 否 |
| POST | `/api/user/logout` | 用户登出 | 是 |
| GET | `/api/user/:id` | 用户主页 | 否 |
| PUT | `/api/user/profile` | 编辑资料 | 是 |
| GET | `/api/user/:id/notes` | 用户笔记列表 | 否 |
| GET | `/api/user/:id/liked` | 用户点赞列表 | 否 |

### 笔记模块

| 方法 | 路径 | 说明 | 认证 |
|------|------|------|------|
| POST | `/api/note` | 发布笔记 | 是 |
| POST | `/api/note/draft` | 保存草稿 | 是 |
| PUT | `/api/note/:id/publish` | 草稿转发布 | 是 |
| GET | `/api/note/:id` | 笔记详情 | 否 |

### 互动模块

| 方法 | 路径 | 说明 | 认证 |
|------|------|------|------|
| POST | `/api/like` | 点赞/取消点赞 | 是 |
| POST | `/api/like/status` | 查询是否已点赞 | 是 |

### 社交模块

| 方法 | 路径 | 说明 | 认证 |
|------|------|------|------|
| POST | `/api/user/:id/follow` | 关注/取关 | 是 |
| GET | `/api/user/:id/follow/status` | 关注状态 | 是 |
| GET | `/api/user/:id/following` | 关注列表 | 是 |
| GET | `/api/user/:id/followers` | 粉丝列表 | 是 |
| POST | `/api/user/:id/block` | 拉黑/解除 | 是 |

### 评论模块

| 方法 | 路径 | 说明 | 认证 |
|------|------|------|------|
| POST | `/api/comment` | 发表评论 | 是 |
| POST | `/api/comment/:id/reply` | 回复评论 | 是 |
| DELETE | `/api/comment/:id` | 删除评论 | 是 |
| GET | `/api/note/:id/comments` | 评论列表 | 否 |
| GET | `/api/comment/:id/replies` | 子评论列表 | 否 |

### 通知模块

| 方法 | 路径 | 说明 | 认证 |
|------|------|------|------|
| GET | `/api/notification` | 通知列表 | 是 |
| GET | `/api/notification/unread` | 未读计数 | 是 |
| POST | `/api/notification/read-all` | 全部已读 | 是 |
| GET | `/api/notification/stream` | SSE 实时推送 | 是 |

### Feed 模块

| 方法 | 路径 | 说明 | 认证 |
|------|------|------|------|
| GET | `/api/feed/discover` | 发现页 | 否 |
| GET | `/api/feed/hot` | 热榜 | 否 |

### 上传模块

| 方法 | 路径 | 说明 | 认证 |
|------|------|------|------|
| POST | `/api/upload/image` | 上传图片 | 是 |

## 技术亮点

1. **Feed 推拉结合**：大 V 发帖不推送，用户刷 Feed 时实时拉取合并，避免百万级 ZADD 写放大
2. **关注链路 DB 先写**：先落 MySQL 再发 MQ 更新 Redis 缓存，Redis 宕机不影响写入
3. **点赞全链路 Redis 化**：Lua 脚本原子完成 ZSet + 计数更新，微秒级返回
4. **缓存击穿防护**：singleflight 合并并发请求 + 双重检查
5. **三层防攻击体系**：布隆过滤器 + Redis 缓存 + DB 查询
6. **MQ 可靠投递**：直接发 MQ + 本地消息表兜底
7. **MongoDB 存储评论**：楼中楼树形结构天然适配文档模型
8. **通知未读计数简化**：Redis Hash 分类计数，一键归零
9. **SSE 实时推送**：比 WebSocket 轻量，离线只写 DB 不推送
10. **分布式 ID 生成**：用户 ID 用 Redis INCR，其他实体用 Snowflake
11. **可重入分布式锁**：基于 Redis Hash，支持看门狗自动续期
12. **防重复提交**：Redis SETNX 幂等校验

## 相关文档

- [API 接口文档](docs/api.md)
- [系统设计文档](docs/design.md)
- [模块说明](docs/modules.md)
- [数据库设计](docs/db-design.md)

## 许可证

MIT License
