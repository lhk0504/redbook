package http

import (
	"log"

	"redbook/config"
	"redbook/internal/feed"
	"redbook/internal/interaction"
	"redbook/internal/middleware"
	"redbook/internal/mq/producer"
	"redbook/internal/note"
	"redbook/internal/social"
	"redbook/internal/upload"
	"redbook/internal/user"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

// SetRouter 初始化所有模块的路由。
// db 已连接的 GORM 实例，prod 为 MQ 生产者，内部按模块垂直切片组装 handler/service/repo。
func SetRouter(db *gorm.DB, prod producer.Producer, cfg *config.Config) *gin.Engine {
	r := gin.Default()
	if err := r.SetTrustedProxies(nil); err != nil {
		log.Printf("SetTrustedProxies failed: %v", err)
	}

	// —— user 模块 ————————————————————————————————
	userRepo := user.NewUserRepository(db)
	userService := user.NewUserService(db, userRepo)
	userHandler := user.NewUserHandler(userService)

	userGroup := r.Group("/api/user")
	{
		userGroup.POST("/register", userHandler.CreateUser)
		userGroup.POST("/login", userHandler.Login)
		userGroup.POST("/refresh", userHandler.Refresh)
	}

	// 用户主页（公开接口）
	r.GET("/api/user/:uid", userHandler.GetUserProfile)

	authGroup := r.Group("/api/user", middleware.Auth())
	{
		authGroup.POST("/logout", userHandler.Logout)
	}

	// —— note 模块 ————————————————————————————————
	noteRepo := note.NewNoteRepository(db)
	noteService := note.NewNoteService(db, noteRepo, &userQuerierAdapter{userService})
	noteHandler := note.NewNoteHandler(noteService)

	// 公开接口（无需登录）
	notePublic := r.Group("/api/note")
	{
		notePublic.GET("/:id", noteHandler.GetNoteDetail) // 笔记详情
	}

	// 需要登录的接口
	noteAuth := r.Group("/api/note", middleware.Auth())
	{
		noteAuth.POST("", noteHandler.CreateNote)              // 发布笔记
		noteAuth.POST("/draft", noteHandler.SaveDraft)         // 保存草稿
		noteAuth.PUT("/:id/publish", noteHandler.PublishDraft) // 草稿转发布
	}

	// 用户笔记列表（公开接口）
	r.GET("/api/user/:uid/notes", noteHandler.GetUserNotes)

	// —— interaction 模块 ————————————————————————————————
	likeService := interaction.NewLikeService(db, prod)
	likeHandler := interaction.NewLikeHandler(likeService)

	likeAuth := r.Group("/api/like", middleware.Auth())
	{
		likeAuth.POST("", likeHandler.Like)          // 点赞/取消点赞
		likeAuth.POST("/status", likeHandler.IsLiked) // 是否已点赞
	}

	// —— social 模块 ————————————————————————————————
	socialRepo := social.NewSocialRepository(db)
	socialService := social.NewSocialService(db, socialRepo, prod)
	socialHandler := social.NewSocialHandler(socialService)

	socialAuth := r.Group("/api/user", middleware.Auth())
	{
		socialAuth.POST("/:uid/follow", socialHandler.Follow)                // 关注/取关
		socialAuth.GET("/:uid/follow/status", socialHandler.GetFollowStatus) // 关注状态
		socialAuth.GET("/:uid/following", socialHandler.GetFollowingList)    // 关注列表
		socialAuth.GET("/:uid/followers", socialHandler.GetFollowerList)     // 粉丝列表
		socialAuth.POST("/:uid/block", socialHandler.Block)                  // 拉黑/解除
	}

	// —— upload 模块 ————————————————————————————————
	uploadService := upload.NewUploadService(cfg.Upload.Path, cfg.Upload.MaxSize)
	uploadHandler := upload.NewUploadHandler(uploadService)

	uploadAuth := r.Group("/api/upload", middleware.Auth())
	{
		uploadAuth.POST("/image", uploadHandler.UploadImage)
	}

	// 静态文件服务
	r.Static("/uploads", cfg.Upload.Path)

	// —— feed 模块 ————————————————————————————————
	feedService := feed.NewFeedService(db)
	feedHandler := feed.NewFeedHandler(feedService)

	feedGroup := r.Group("/api/feed")
	{
		feedGroup.GET("/discover", feedHandler.DiscoverFeed) // 发现页
	}

	return r
}
