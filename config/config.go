// Package config 提供应用配置管理，基于 Viper 实现多环境配置文件读取与热加载。
//
// 使用方式：
//   - 在 main.go 中调用 config.Init("./config/config.dev.yaml") 初始化
//   - 通过 config.Conf 全局变量访问配置项
//   - 配置文件发生变更时自动热加载至 config.Conf
package config

import (
	"fmt"

	"github.com/fsnotify/fsnotify"
	"github.com/spf13/viper"
)

// Config 全局配置结构体，mapstructure tag 与 yaml 配置文件的 key 对应。
// 运行期间通过 config.Conf 访问。
type Config struct {
	Server   ServerConfig   `mapstructure:"server"`    // HTTP 服务相关配置
	Log      LogConfig      `mapstructure:"log"`       // Zap 日志相关配置
	MySQL    MySQLConfig    `mapstructure:"mysql"`     // MySQL 数据库连接配置
	Redis    RedisConfig    `mapstructure:"redis"`     // Redis 连接配置
	JWT      JWTConfig      `mapstructure:"jwt"`       // JWT 双 Token 配置
	MinIO    MinIOConfig    `mapstructure:"minio"`     // MinIO 对象存储配置
	RocketMQ RocketMQConfig `mapstructure:"rocketmq"`  // RocketMQ 消息队列配置
	Meili    MeiliConfig    `mapstructure:"meilisearch"` // Meilisearch 搜索引擎配置
	Snow     SnowConfig     `mapstructure:"snowflake"`  // Snowflake ID 生成器 worker_id
	Upload   UploadConfig   `mapstructure:"upload"`      // 文件上传配置
	MongoDB  MongoDBConfig  `mapstructure:"mongodb"`     // MongoDB 连接配置
}

// ServerConfig HTTP 服务配置
type ServerConfig struct {
	Port int    `mapstructure:"port"` // 监听端口，如 8080
	Mode string `mapstructure:"mode"` // Gin 运行模式：debug / release / test
}

// LogConfig Zap 日志配置
type LogConfig struct {
	Level      string `mapstructure:"level"`       // 日志级别：debug / info / warn / error
	Filename   string `mapstructure:"filename"`    // 日志文件路径，如 logs/redbook.log
	MaxSize    int    `mapstructure:"max_size"`    // 单个日志文件最大大小（MB），超过后轮转
	MaxBackups int    `mapstructure:"max_backups"` // 保留的旧日志文件最大数量
	MaxAge     int    `mapstructure:"max_age"`     // 旧日志文件最长保留天数
	Compress   bool   `mapstructure:"compress"`    // 是否压缩旧日志文件
}

// MySQLConfig MySQL 数据库连接配置
type MySQLConfig struct {
	Host         string `mapstructure:"host"`          // 数据库地址
	Port         int    `mapstructure:"port"`          // 数据库端口
	User         string `mapstructure:"user"`          // 用户名
	Password     string `mapstructure:"password"`      // 密码
	Database     string `mapstructure:"database"`      // 数据库名
	MaxOpenConns int    `mapstructure:"max_open_conns"` // 最大打开连接数
	MaxIdleConns int    `mapstructure:"max_idle_conns"` // 最大空闲连接数
}

// DSN 返回 MySQL 连接字符串，供 GORM 初始化使用。
func (m *MySQLConfig) DSN() string {
	return fmt.Sprintf("%s:%s@tcp(%s:%d)/%s?charset=utf8mb4&parseTime=True&loc=Local",
		m.User, m.Password, m.Host, m.Port, m.Database)
}

// RedisConfig Redis 连接配置
type RedisConfig struct {
	Host     string `mapstructure:"host"`     // Redis 地址
	Port     int    `mapstructure:"port"`     // Redis 端口
	Password string `mapstructure:"password"` // 密码，无密码为空
	DB       int    `mapstructure:"db"`       // 数据库编号，默认 0
	PoolSize int    `mapstructure:"pool_size"` // 连接池大小
}

// Addr 返回 Redis 地址字符串 "host:port"。
func (r *RedisConfig) Addr() string {
	return fmt.Sprintf("%s:%d", r.Host, r.Port)
}

// JWTConfig JWT 认证配置，采用双 Token 机制（access + refresh）。
type JWTConfig struct {
	AccessSecret  string `mapstructure:"access_secret"`  // access token 签名密钥
	RefreshSecret string `mapstructure:"refresh_secret"` // refresh token 签名密钥
	AccessExpire  int    `mapstructure:"access_expire"`  // access token 过期时间（分钟）
	RefreshExpire int    `mapstructure:"refresh_expire"` // refresh token 过期时间（分钟）
}

// MinIOConfig MinIO 对象存储配置
type MinIOConfig struct {
	Endpoint  string `mapstructure:"endpoint"`   // MinIO 服务地址，如 127.0.0.1:9000
	AccessKey string `mapstructure:"access_key"` // 访问密钥
	SecretKey string `mapstructure:"secret_key"` // 秘密密钥
	Bucket    string `mapstructure:"bucket"`     // 存储桶名称
	UseSSL    bool   `mapstructure:"use_ssl"`    // 是否使用 HTTPS
}

// RocketMQConfig RocketMQ 消息队列配置
type RocketMQConfig struct {
	NameServer string `mapstructure:"name_server"` // Name Server 地址
	GroupName  string `mapstructure:"group_name"`  // Consumer Group 名称
}

// MeiliConfig Meilisearch 搜索引擎配置
type MeiliConfig struct {
	Host   string `mapstructure:"host"`    // Meilisearch 服务地址，如 http://127.0.0.1:7700
	APIKey string `mapstructure:"api_key"` // API 密钥
}

// SnowConfig Snowflake ID 生成器配置
type SnowConfig struct {
	WorkerID int64 `mapstructure:"worker_id"` // 工作节点 ID（0~1023），多实例部署时需唯一
}

// UploadConfig 文件上传配置
type UploadConfig struct {
	Path    string `mapstructure:"path"`     // 本地存储路径，如 "./uploads"
	MaxSize int64  `mapstructure:"max_size"` // 单文件最大字节数，默认 10MB
}

// MongoDBConfig MongoDB 连接配置
type MongoDBConfig struct {
	URI      string `mapstructure:"uri"`      // 连接 URI
	Database string `mapstructure:"database"` // 数据库名
}

// Conf 全局配置实例，Init 后可通过此变量读取任意配置项。
var Conf = new(Config)

// Init 读取指定路径的 yaml 配置文件并解析到 Conf 中。
// 同时注册文件变更监听，实现配置热加载（无需重启服务）。
//
//	filepath: yaml 配置文件的绝对或相对路径，如 "./config/config.dev.yaml"
func Init(filepath string) error {
	// 设置配置文件路径
	viper.SetConfigFile(filepath)
	viper.SetConfigType("yaml")

	// 读取配置文件
	if err := viper.ReadInConfig(); err != nil {
		return fmt.Errorf("read config file: %w", err)
	}

	// 将配置反序列化到结构体
	if err := viper.Unmarshal(Conf); err != nil {
		return fmt.Errorf("unmarshal config: %w", err)
	}

	// 监听配置文件变更，实现热加载
	viper.WatchConfig()
	viper.OnConfigChange(func(e fsnotify.Event) {
		fmt.Printf("config changed: %s\n", e.Name)
		if err := viper.Unmarshal(Conf); err != nil {
			fmt.Printf("hot reload config: %v\n", err)
		}
	})

	return nil
}
