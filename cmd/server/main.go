package main

import (
	"fmt"
	"log"

	"redbook/config"
	"redbook/internal/http"
	"redbook/internal/middleware"
	redisPkg "redbook/internal/pkg/redis"
	"redbook/internal/pkg/snowflake"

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

	// 6. 初始化路由
	r := http.SetRouter(db)

	// 7. 启动 HTTP 服务
	addr := fmt.Sprintf(":%d", cfg.Server.Port)
	fmt.Printf("server starting on http://127.0.0.1%s\n", addr)
	if err := r.Run(addr); err != nil {
		log.Fatalf("server startup failed: %v", err)
	}
}
