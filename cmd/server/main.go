package main

import (
	"context"
	"fmt"
	"log"
	"os"
	"os/signal"
	"redbook/internal/notification"
	"syscall"

	"redbook/config"
	"redbook/internal/comment"
	"redbook/internal/feed"
	"redbook/internal/http"
	"redbook/internal/middleware"
	"redbook/internal/mq"
	"redbook/internal/mq/consumer"
	"redbook/internal/mq/producer"
	"redbook/internal/pkg/mongodb"
	redisPkg "redbook/internal/pkg/redis"
	"redbook/internal/pkg/snowflake"
	"redbook/internal/social"

	"gorm.io/driver/mysql"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func main() {
	// 1. 初始化配置
	if err := config.Init("config/config.dev.yaml"); err != nil {
		log.Fatalf("init config failed: %v", err)
	}
	cfg := config.Conf

	// 2. 初始化 Zap 日志
	middleware.InitLogger(&cfg.Log)

	// 3. 初始化 Snowflake ID 生成器
	if err := snowflake.Init("2024-01-01", cfg.Snow.WorkerID); err != nil {
		log.Fatalf("init snowflake failed: %v", err)
	}

	// 4. 连接 MySQL
	db, err := gorm.Open(mysql.Open(cfg.MySQL.DSN()), &gorm.Config{
		Logger: logger.Default.LogMode(logger.Info),
	})
	if err != nil {
		log.Fatalf("connect mysql failed: %v", err)
	}
	sqlDB, _ := db.DB()
	sqlDB.SetMaxOpenConns(cfg.MySQL.MaxOpenConns)
	sqlDB.SetMaxIdleConns(cfg.MySQL.MaxIdleConns)
	fmt.Println("mysql connected")

	// 5. 连接 Redis
	if err := redisPkg.Init(&cfg.Redis); err != nil {
		log.Fatalf("connect redis failed: %v", err)
	}
	fmt.Println("redis connected")

	// 5.1 连接 MongoDB
	if err := mongodb.Init(&cfg.MongoDB); err != nil {
		log.Fatalf("connect mongodb failed: %v", err)
	}

	// 创建评论索引
	commentRepo := comment.NewCommentRepository()
	if err := commentRepo.CreateIndexes(context.Background()); err != nil {
		log.Fatalf("create comment indexes failed: %v", err)
	}

	// 6. 初始化 RocketMQ 生产者
	prod, err := producer.NewRocketMQProducer(
		cfg.RocketMQ.NameServer,
		cfg.RocketMQ.GroupName,
	)
	if err != nil {
		log.Fatalf("init rocketmq producer failed: %v", err)
	}
	defer prod.Shutdown()
	fmt.Println("rocketmq producer connected")

	// 7. 启动审核 Consumer（监听 note_publish topic，审核通过后 status 1→2）
	auditConsumer, err := consumer.NewAuditConsumer(db, cfg.RocketMQ.NameServer)
	if err != nil {
		log.Fatalf("init audit consumer failed: %v", err)
	}
	defer auditConsumer.Shutdown()

	// 7.1 启动点赞 Consumer（监听 interaction topic，异步写 t_like 表）
	likeConsumer, err := consumer.NewLikeConsumer(db, cfg.RocketMQ.NameServer)
	if err != nil {
		log.Fatalf("init like consumer failed: %v", err)
	}
	defer likeConsumer.Shutdown()

	// 7.2 启动关注 Consumer（监听 redbook-social_follow topic，异步更新 Redis 缓存 + DB 计数）
	socialRepo := social.NewSocialRepository(db)
	followConsumer, err := consumer.NewFollowConsumer(cfg.RocketMQ.NameServer, socialRepo)
	if err != nil {
		log.Fatalf("init follow consumer failed: %v", err)
	}
	defer followConsumer.Shutdown()
	// 7.3 启动通知 Consumer
	notifRepo := notification.NewNotificationRepository(db)
	sseManager := notification.NewSSEManager()
	notifService := notification.NewNotificationService(notifRepo, sseManager)
	notifConsumer, err := consumer.NewNotificationConsumer(cfg.RocketMQ.NameServer, notifService)
	if err != nil {
		log.Fatalf("init notification consumer failed: %v", err)
	}
	defer notifConsumer.Shutdown()

	// 7.4 启动评论 Consumer
	commentConsumer, err := consumer.NewCommentConsumer(cfg.RocketMQ.NameServer)
	if err != nil {
		log.Fatalf("init comment consumer failed: %v", err)
	}
	defer commentConsumer.Shutdown()

	// 8. 启动后台 worker（轮询本地消息表 → 发送到 MQ）
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go mq.StartWorker(ctx, db, prod)

	// 9. 启动大 V 活跃粉丝刷新任务
	go feed.StartActiveFollowerRefresh(ctx, db)

	// 8. 初始化路由
	r := http.SetRouter(db, prod, config.Conf)

	// 9. 启动 HTTP 服务（非阻塞）
	addr := fmt.Sprintf(":%d", cfg.Server.Port)
	fmt.Printf("server starting on http://127.0.0.1%s\n", addr)
	go func() {
		if err := r.Run(addr); err != nil {
			log.Fatalf("server startup failed: %v", err)
		}
	}()

	// 10. 优雅关闭：收到 SIGINT/SIGTERM 时 cancel worker 并退出
	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)
	<-quit
	cancel()
	fmt.Println("server shutting down")
}
