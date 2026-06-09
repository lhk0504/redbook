package http

import (
	"log"
	"redbook/internal/notification"

	"redbook/config"
	"redbook/internal/comment"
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
	r.Use(middleware.BigIntAsString())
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
	r.GET("/api/user/:id", userHandler.GetUserProfile)

	authGroup := r.Group("/api/user", middleware.Auth())
	{
		authGroup.POST("/logout", userHandler.Logout)
		authGroup.PUT("/profile", userHandler.EditProfile)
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
	noteAuth := r.Group("/api/note", middleware.Auth(), middleware.TrackActivity())
	{
		noteAuth.POST("", middleware.Idempotency(), noteHandler.CreateNote) // 发布笔记
		noteAuth.POST("/draft", noteHandler.SaveDraft)                      // 保存草稿
		noteAuth.PUT("/:id/publish", noteHandler.PublishDraft)              // 草稿转发布
	}

	// 用户笔记列表（公开接口）
	r.GET("/api/user/:id/notes", noteHandler.GetUserNotes)

	// —— interaction 模块 ————————————————————————————————
	likeService := interaction.NewLikeService(db, prod)
	likeHandler := interaction.NewLikeHandler(likeService)

	likeAuth := r.Group("/api/like", middleware.Auth(), middleware.TrackActivity())
	{
		likeAuth.POST("", likeHandler.Like)           // 点赞/取消点赞
		likeAuth.POST("/status", likeHandler.IsLiked) // 是否已点赞
	}

	// 用户点赞列表（公开接口）
	r.GET("/api/user/:id/liked", likeHandler.GetLikedNotes)

	// —— social 模块 ————————————————————————————————
	socialRepo := social.NewSocialRepository(db)
	socialService := social.NewSocialService(db, socialRepo, prod)
	socialHandler := social.NewSocialHandler(socialService)

	socialAuth := r.Group("/api/user", middleware.Auth(), middleware.TrackActivity())
	{
		socialAuth.POST("/:id/follow", middleware.RateLimitByIP(20, 30), middleware.RateLimitByUserID(10, 15), socialHandler.Follow) // 关注/取关（双层限流）
		socialAuth.GET("/:id/follow/status", socialHandler.GetFollowStatus) // 关注状态
		socialAuth.GET("/:id/following", socialHandler.GetFollowingList)    // 关注列表
		socialAuth.GET("/:id/followers", socialHandler.GetFollowerList)     // 粉丝列表
		socialAuth.POST("/:id/block", middleware.RateLimitByUserID(5, 10), socialHandler.Block) // 拉黑/解除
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
	feedService := feed.NewFeedService(db, noteService)
	feedHandler := feed.NewFeedHandler(feedService)

	feedGroup := r.Group("/api/feed", middleware.TrackActivity())
	{
		feedGroup.GET("/discover", feedHandler.DiscoverFeed) // 发现页
		feedGroup.GET("/hot", feedHandler.GetHotList)        // 热榜
	}

	feedAuth := r.Group("/api/feed", middleware.Auth(), middleware.TrackActivity())
	{
		feedAuth.GET("/following", feedHandler.FollowingFeed) // 关注流
	}
	// —— notification 模块 ————————————————————————————————
	notifRepo := notification.NewNotificationRepository(db)
	sseManager := notification.NewSSEManager()
	notifService := notification.NewNotificationService(notifRepo, sseManager)
	notifHandler := notification.NewNotificationHandler(notifService, sseManager)

	notifAuth := r.Group("/api/notification", middleware.Auth())
	{
		notifAuth.GET("", notifHandler.GetNotifications)      // 通知列表
		notifAuth.GET("/unread", notifHandler.GetUnread)      // 未读计数
		notifAuth.POST("/read-all", notifHandler.MarkAllRead) // 全部已读
		notifAuth.GET("/stream", notifHandler.Stream)         // SSE 推送
	}

	// —— comment 模块 ————————————————————————————————
	commentRepo := comment.NewCommentRepository()
	commentService := comment.NewCommentService(db, commentRepo, prod)
	commentHandler := comment.NewCommentHandler(commentService)

	commentAuth := r.Group("/api/comment", middleware.Auth())
	{
		commentAuth.POST("", commentHandler.CreateComment)
		commentAuth.POST("/:id/reply", commentHandler.ReplyComment)
		commentAuth.DELETE("/:id", commentHandler.DeleteComment)
	}
	r.GET("/api/comment/:id/replies", commentHandler.ListReplies)
	r.GET("/api/note/:id/comments", commentHandler.ListComments)

	return r
}
