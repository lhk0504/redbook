package note

import (
	"encoding/json"
	"fmt"
	"redbook/internal/pkg/redis"
	"time"

	"redbook/internal/middleware"
	"redbook/internal/mq"
	"redbook/internal/pkg/errcode"
	"redbook/internal/pkg/snowflake"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

type NoteService struct {
	db       *gorm.DB
	noteRepo *NoteRepository
}

func NewNoteService(db *gorm.DB, noteRepo *NoteRepository) *NoteService {
	return &NoteService{db: db, noteRepo: noteRepo}
}

const (
	StatusDraft     = 0 // 草稿
	StatusAuditing  = 1 // 审核中
	StatusPublished = 2 // 已发布
	StatusViolated  = 3 // 违规
)

// PublishNote 发布笔记（status=1 审核中，MQ 审核通过后改为 2）。
func (s *NoteService) PublishNote(c *gin.Context, req *CreateNoteRequest) (int64, error) {
	return s.create(c, req, StatusAuditing)
}

// SaveDraft 保存草稿（status=0）。
func (s *NoteService) SaveDraft(c *gin.Context, req *CreateNoteRequest) (int64, error) {
	return s.create(c, req, StatusDraft)
}

// DraftToPublish 草稿转发布。
func (s *NoteService) DraftToPublish(c *gin.Context, noteID int64) error {
	claims := middleware.GetClaims(c)
	if claims == nil {
		return errcode.ErrUnauthorized
	}

	// 更新状态：草稿(0) → 审核中(1)
	if err := s.noteRepo.UpdateNoteStatus(c, noteID, claims.UserID(), StatusDraft, StatusAuditing); err != nil {
		if err == gorm.ErrRecordNotFound {
			return errcode.ErrNoteNotFound
		}
		return errcode.ErrDB
	}

	// 写本地消息表触发异步处理
	payload, _ := json.Marshal(map[string]interface{}{
		"note_id": noteID,
		"user_id": claims.UserID(),
		"action":  "publish",
	})
	msg := &mq.LocalMessage{
		ID:          snowflake.GenID(),
		Topic:       "note_publish",
		Key:         fmt.Sprintf("note:%d", noteID),
		Payload:     string(payload),
		Status:      mq.MsgStatusPending,
		NextRetryAt: time.Now(),
	}
	if err := s.noteRepo.CreateLocalMessage(c, msg); err != nil {
		return errcode.ErrMQ
	}

	return nil
}

// create 通用创建笔记逻辑，status 决定是发布还是草稿。
// 使用 GORM Transaction 保证事务原子性。
func (s *NoteService) create(c *gin.Context, req *CreateNoteRequest, status int8) (int64, error) {
	claims := middleware.GetClaims(c)
	if claims == nil {
		return 0, errcode.ErrUnauthorized
	}
	// TODO 先不校验话题列表
	// 1. 校验话题 ID 是否存在（事务外校验，减少锁持有时间）
	//if len(req.TopicIDs) > 0 {
	//	existMap, err := s.noteRepo.CheckTopicsExist(c, req.TopicIDs)
	//	if err != nil {
	//		return 0, errcode.ErrDB
	//	}
	//	for _, id := range req.TopicIDs {
	//		if !existMap[id] {
	//			return 0, errcode.ErrTopicNotFound
	//		}
	//	}
	//}

	// 2. 组装笔记实体
	noteID := snowflake.GenID()
	note := &Note{
		ID:         noteID,
		UserID:     claims.UserID(),
		Title:      req.Title,
		Content:    req.Content,
		Images:     JSONStrings(req.Images),
		Tags:       JSONStrings(req.Tags),
		Type:       1,
		Status:     status,
		Visibility: 1,
		Longitude:  req.Longitude,
		Latitude:   req.Latitude,
		City:       req.City,
	}

	// 3. 事务内写入
	err := s.db.Transaction(func(tx *gorm.DB) error {
		// INSERT t_note
		if err := tx.WithContext(c).Create(note).Error; err != nil {
			return err
		}

		// TODO 先不进行话题插入
		// INSERT t_note_topic（批量插入）
		//if len(req.TopicIDs) > 0 {
		//	records := make([]topic.NoteTopic, 0, len(req.TopicIDs))
		//	for _, tid := range req.TopicIDs {
		//		records = append(records, topic.NoteTopic{
		//			ID:      snowflake.GenID(),
		//			NoteID:  note.ID,
		//			TopicID: tid,
		//		})
		//	}
		//	if err := tx.WithContext(c).Create(&records).Error; err != nil {
		//		return err
		//	}
		//}

		// INSERT t_note_count
		if err := tx.WithContext(c).Create(&NoteCount{NoteID: note.ID}).Error; err != nil {
			return err
		}

		// INSERT t_local_message（审核中状态写入，草稿不触发 MQ）
		if status == StatusAuditing {
			payload, _ := json.Marshal(map[string]interface{}{
				"note_id": note.ID,
				"user_id": note.UserID,
				"action":  "publish",
			})
			msg := &mq.LocalMessage{
				ID:          snowflake.GenID(),
				Topic:       "note_publish",
				Key:         fmt.Sprintf("note:%d", note.ID),
				Payload:     string(payload),
				Status:      mq.MsgStatusPending,
				NextRetryAt: time.Now(),
			}
			if err := tx.WithContext(c).Create(msg).Error; err != nil {
				return err
			}
		}

		return nil
	})
	if err != nil {
		return 0, errcode.ErrDB
	}

	return noteID, nil
}
func (s *NoteService) selectByNoteId(ctx *gin.Context, noteId int64) (*NoteDetailResponse, error) {
	// TODO 完成查询笔记详情接口
	exists, err := redis.Client.BFExists(ctx, redis.NOTEISEXISTBLOOM, noteId).Result()
	if err != nil {
		return nil, err
	}
	// 布隆过滤器中不存在，说明是真的不存在，直接返回
	if !exists {
		return nil, errcode.ErrNoteNotFound
	}
	// 查询缓存中是否存在
	// 查询笔记详情
	//redis.Client.Get()
	return nil, errcode.ErrNoteNotFound
}
