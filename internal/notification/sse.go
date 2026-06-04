package notification

import (
	"encoding/json"
	"fmt"
	"io"
	"log"
	"sync"
	"time"

	"redbook/internal/middleware"
	"redbook/internal/pkg/errcode"
	"redbook/internal/pkg/response"

	"github.com/gin-gonic/gin"
)

// SSEManager 管理所有在线用户的 SSE 连接。
type SSEManager struct {
	mu      sync.RWMutex
	clients map[int64]chan *NotificationResponse
}

func NewSSEManager() *SSEManager {
	return &SSEManager{
		clients: make(map[int64]chan *NotificationResponse),
	}
}

// Register 注册用户的 SSE 连接。
func (m *SSEManager) Register(userID int64) <-chan *NotificationResponse {
	m.mu.Lock()
	defer m.mu.Unlock()
	ch := make(chan *NotificationResponse, 100)
	m.clients[userID] = ch
	log.Printf("[SSE] user %d connected", userID)
	return ch
}

// Unregister 注销用户的 SSE 连接。
func (m *SSEManager) Unregister(userID int64) {
	m.mu.Lock()
	defer m.mu.Unlock()

	if ch, ok := m.clients[userID]; ok {
		close(ch)
		delete(m.clients, userID)
		log.Printf("[SSE] user %d disconnected", userID)
	}
}

// Send 向在线用户推送通知。
func (m *SSEManager) Send(userID int64, notification *NotificationResponse) {
	m.mu.RLock()
	ch, ok := m.clients[userID]
	m.mu.RUnlock()
	if ok {
		select {
		case ch <- notification:
		default:
			log.Printf("[SSE] user %d channel full, dropping notification", userID)
		}
	}
}

// HandleSSE 处理 SSE 连接请求。
// GET /api/notification/stream
func (m *SSEManager) HandleSSE(c *gin.Context) {
	claims := middleware.GetClaims(c)
	if claims == nil {
		response.Error(c, errcode.ErrUnauthorized)
		return
	}

	// 设置 SSE 响应头
	c.Header("Content-Type", "text/event-stream")
	c.Header("Cache-Control", "no-cache")
	c.Header("Connection", "keep-alive")
	c.Header("Access-Control-Allow-Origin", "*")

	ch := m.Register(claims.UserID)
	defer m.Unregister(claims.UserID)

	c.Stream(func(w io.Writer) bool {
		select {
		case notification, ok := <-ch:
			if !ok {
				return false
			}
			data, _ := json.Marshal(notification)
			fmt.Fprintf(w, "data: %s\n\n", data)
			return true
		case <-time.After(30 * time.Second):
			fmt.Fprintf(w, ": heartbeat\n\n")
			return true
		case <-c.Request.Context().Done():
			return false
		}
	})
}
