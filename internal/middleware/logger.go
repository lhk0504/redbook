// Package middleware 提供 Gin 框架的中间件，包括日志、认证、限流、CORS 等。
//
// 本文件实现请求日志中间件和 Zap 日志初始化。
//
// 使用方式：
//   - main.go 中调用 middleware.InitLogger(&config.Conf.Log) 初始化全局 Logger
//   - 路由注册时 r.Use(middleware.GinLogger()) 添加请求日志记录
package middleware

import (
	"time"

	"redbook/config"

	"github.com/gin-gonic/gin"
	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"
	"gopkg.in/natefinch/lumberjack.v2"
)

// Logger 全局 Zap 日志实例，可通过 middleware.Logger 调用。
// 初始化后也可通过 zap.L() 获取（InitLogger 中调用了 ReplaceGlobals）。
var Logger *zap.Logger

// InitLogger 初始化 Zap 日志组件。
//
// 日志会同时输出到标准输出和指定文件。
// 日志文件支持自动轮转（基于大小的滚动），旧文件可选择压缩。
//
//	cfg: 来自 config.Conf.Log 的日志配置
func InitLogger(cfg *config.LogConfig) {
	// 创建日志写入器（文件轮转 + 标准输出）
	writeSyncer := getLogWriter(cfg.Filename, cfg.MaxSize, cfg.MaxBackups, cfg.MaxAge, cfg.Compress)

	// 解析日志级别
	level := parseLevel(cfg.Level)

	// 创建日志编码器（JSON 格式，ISO8601 时间戳）
	encoder := getEncoder()

	// 组装 core：编码器 + 输出 + 级别
	core := zapcore.NewCore(encoder, writeSyncer, level)

	// 创建 Logger，添加调用者信息和行号
	Logger = zap.New(core, zap.AddCaller(), zap.AddCallerSkip(1))

	// 替换全局 Logger，方便在非 middleware 包中使用 zap.L()
	zap.ReplaceGlobals(Logger)
}

// getEncoder 返回 JSON 格式的编码器配置。
// 输出格式示例：
//
//	{"level":"INFO","time":"2024-01-15T10:30:00.000+0800","caller":"handler/user.go:42","msg":"request","status":200,"method":"GET","path":"/api/user/me","ip":"127.0.0.1","cost":0.005,"body_size":128}
func getEncoder() zapcore.Encoder {
	cfg := zap.NewProductionEncoderConfig()
	cfg.EncodeTime = zapcore.ISO8601TimeEncoder   // 使用 ISO8601 时间格式
	cfg.EncodeLevel = zapcore.CapitalLevelEncoder // 日志级别大写（INFO / ERROR）
	return zapcore.NewJSONEncoder(cfg)
}

// getLogWriter 创建支持日志轮转的 WriteSyncer。
//
// 使用 lumberjack 进行日志文件管理：
//   - MaxSize:    单个文件最大大小（MB），超过后创建新文件
//   - MaxBackups: 最多保留的旧文件数量
//   - MaxAge:     旧文件最长保留天数
//   - Compress:   是否 gzip 压缩旧文件
//
// 同时输出到标准输出（stdout），方便 docker logs 查看。
func getLogWriter(filename string, maxSize, maxBackups, maxAge int, compress bool) zapcore.WriteSyncer {
	// 文件轮转器
	lumber := &lumberjack.Logger{
		Filename:   filename,
		MaxSize:    maxSize,
		MaxBackups: maxBackups,
		MaxAge:     maxAge,
		Compress:   compress,
	}
	// 同时写入文件和标准输出
	return zapcore.NewMultiWriteSyncer(zapcore.AddSync(lumber), zapcore.AddSync(zapcore.Lock(zapcore.AddSync(gin.DefaultWriter))))
}

// parseLevel 将字符串级别转换为 zapcore.Level。
// 不支持的级别默认为 Info。
func parseLevel(level string) zapcore.Level {
	switch level {
	case "debug":
		return zapcore.DebugLevel
	case "info":
		return zapcore.InfoLevel
	case "warn":
		return zapcore.WarnLevel
	case "error":
		return zapcore.ErrorLevel
	default:
		return zapcore.InfoLevel
	}
}

// GinLogger 是 Gin 中间件，自动记录每个 HTTP 请求的耗时、状态码、路径等信息。
//
// 记录字段：
//   status    — HTTP 状态码（200 / 404 / 500 等）
//   method    — 请求方法（GET / POST / PUT / DELETE）
//   path      — 请求路径（含 query string）
//   ip        — 客户端 IP
//   cost      — 请求处理耗时（毫秒）
//   body_size — 响应体大小（字节）
//
// 使用方式：
//
//	r := gin.Default()
//	r.Use(middleware.GinLogger())
func GinLogger() gin.HandlerFunc {
	return func(c *gin.Context) {
		// 记录请求开始时间
		start := time.Now()
		// 记录原始路径和 query string
		path := c.Request.URL.Path
		query := c.Request.URL.RawQuery

		// 执行后续中间件和 handler
		c.Next()

		// 计算耗时
		cost := time.Since(start)
		// 获取响应状态码
		status := c.Writer.Status()

		if Logger == nil {
			return
		}

		// 拼接完整请求路径
		if query != "" {
			path = path + "?" + query
		}

		Logger.Info("request",
			zap.Int("status", status),
			zap.String("method", c.Request.Method),
			zap.String("path", path),
			zap.String("ip", c.ClientIP()),
			zap.Duration("cost", cost),
			zap.Int("body_size", c.Writer.Size()),
		)
	}
}
