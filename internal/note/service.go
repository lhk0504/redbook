package note

import (
	"bytes"
	"context"
	"crypto/md5"
	"encoding/gob"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math/rand"
	"redbook/internal/middleware"
	"redbook/internal/mq"
	"redbook/internal/pkg/cache"
	"redbook/internal/pkg/errcode"
	iredis "redbook/internal/pkg/redis"
	redis_lock "redbook/internal/pkg/redis-lock"
	"redbook/internal/pkg/snowflake"
	"strconv"
	"time"

	"github.com/gin-gonic/gin"
	redis "github.com/redis/go-redis/v9"
	"golang.org/x/sync/singleflight"
	"gorm.io/gorm"
)

// sfNote 用于合并对同一笔记的并发查询，防止缓存击穿。
// 当多个请求同时 miss 缓存时，只有第一个请求实际查询 MySQL，
// 其余请求等待并共享同一结果。
var sfNote = &singleflight.Group{}

// UserQuerier 用户信息查询接口，由 user.UserService 实现。
// note 模块通过此接口获取用户信息，避免直接依赖 user 包的具体实现。
type UserQuerier interface {
	// GetUserByID 根据用户 ID 查询用户公开信息，不存在返回 nil, nil。
	GetUserByID(ctx context.Context, id int64) (*UserInfoBrief, error)
	// GetUsersByIDs 根据用户 ID 列表批量查询用户公开信息。
	GetUsersByIDs(ctx context.Context, ids []int64) ([]*UserInfoBrief, error)
}

// UserInfoBrief 用户公开信息（note 模块视角），与 user.UserInfoResponse 字段对齐。
type UserInfoBrief struct {
	ID       int64
	UID      string
	Nickname string
	Avatar   string
}

type NoteService struct {
	db       *gorm.DB
	noteRepo *NoteRepository
	userQ    UserQuerier
}

func NewNoteService(db *gorm.DB, noteRepo *NoteRepository, userQ UserQuerier) *NoteService {
	return &NoteService{db: db, noteRepo: noteRepo, userQ: userQ}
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
	if err := s.noteRepo.UpdateNoteStatus(c, noteID, claims.UserID, StatusDraft, StatusAuditing); err != nil {
		if err == gorm.ErrRecordNotFound {
			return errcode.ErrNoteNotFound
		}
		return errcode.ErrDB
	}

	// 写本地消息表触发异步处理
	payload, _ := json.Marshal(map[string]interface{}{
		"note_id": noteID,
		"user_id": claims.UserID,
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

	var buf bytes.Buffer
	if err := gob.NewEncoder(&buf).Encode(req); err != nil {
		return -1, err
	}
	raw := fmt.Sprintf("%s|%s|%s", claims.UserID, c.Request.URL.Path, buf.Bytes())
	hash := md5.Sum([]byte(raw))
	client, err := redis_lock.NewRedisLock(c, iredis.Client, hex.EncodeToString(hash[:]))
	if err != nil {
		return -1, err
	}
	// 加防重复提交锁
	client.Lock(c)
	defer client.UnLock(c)
	// 2. 组装笔记实体
	noteID := snowflake.GenID()
	note := &Note{
		ID:         noteID,
		UserID:     claims.UserID,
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
	err = s.db.Transaction(func(tx *gorm.DB) error {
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
				"note_id":     note.ID,
				"user_id":     note.UserID,
				"action":      "publish",
				"create_time": note.CreatedAt,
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

// GetNoteDetail 查询笔记详情，三级策略：Bloom Filter → Redis Cache → MySQL。
//
// 命中链路：
//  1. Bloom Filter 快速判断笔记是否存在（拦截缓存穿透）
//  2. Redis Hash 缓存命中直接返回（含基础信息 + 计数）
//  3. 缓存未命中通过 singleflight 合并并发请求，回源 MySQL 后回填缓存
func (s *NoteService) GetNoteDetail(ctx *gin.Context, noteID int64) (*NoteDetailResponse, error) {
	// —— 1. Bloom Filter 快速判断 ————————————————————
	exists, err := iredis.Client.BFExists(ctx, iredis.NOTEISEXISTBLOOM, noteID).Result()
	if err != nil {
		// Bloom Filter 异常不阻塞查询，降级走缓存/DB
	}
	if err == nil && !exists {
		return nil, errcode.ErrNoteNotFound
	}

	// —— 2. Redis 缓存查询 ——————————————————————————
	resp, err := s.getNoteFromCache(ctx, noteID)
	if err == nil && resp != nil {
		return resp, nil
	}

	// —— 3. 缓存未命中，singleflight 合并并发请求 ——
	sfKey := fmt.Sprintf("note:%d", noteID)
	respI, err, _ := sfNote.Do(sfKey, func() (interface{}, error) {
		// 双重检查：可能在等待期间其他请求已经回填了缓存
		if cached, err := s.getNoteFromCache(context.Background(), noteID); err == nil && cached != nil {
			return cached, nil
		}

		// 回源 MySQL
		dbResp, err := s.getNoteFromDB(context.Background(), noteID)
		if err != nil {
			return nil, err
		}

		// 异步回填笔记缓存（用户缓存由 UserService 内部管理）
		go warmNoteCache(context.Background(), dbResp)

		return dbResp, nil
	})
	if err != nil {
		return nil, err
	}

	return respI.(*NoteDetailResponse), nil
}

// GetUserNotes 查询用户笔记列表，基于 user:notes:{uid} ZSet + 批量缓存。
//
//	uid:    目标用户 ID
//	cursor: 游标（上一页最后一条的 noteID，首页传 0）
//	limit:  每页数量
func (s *NoteService) GetUserNotes(ctx *gin.Context, userID int64, cursor int64, limit int) ([]*NoteDetailResponse, int64, bool, error) {
	zsetKey := cache.UserNotesKey(userID)

	var noteIDStrs []string
	var err error

	if cursor > 0 {
		// cursor 分页：取 score < cursor_score 的记录
		cursorScore, err := iredis.Client.ZScore(ctx, zsetKey, strconv.FormatInt(cursor, 10)).Result()
		if err != nil && err != redis.Nil {
			return nil, 0, false, errcode.ErrRedis
		}
		noteIDStrs, err = iredis.Client.ZRevRangeByScore(ctx, zsetKey, &redis.ZRangeBy{
			Min:   "-inf",
			Max:   fmt.Sprintf("(%f", cursorScore), // ( 表示不包含
			Count: int64(limit + 1),
		}).Result()
	} else {
		// 首页：直接取前 limit+1 条
		noteIDStrs, err = iredis.Client.ZRevRange(ctx, zsetKey, 0, int64(limit)).Result()
	}
	if err != nil {
		return nil, 0, false, errcode.ErrRedis
	}

	if len(noteIDStrs) == 0 {
		return nil, 0, false, nil
	}

	// 判断是否有下一页
	hasMore := len(noteIDStrs) > limit
	if hasMore {
		noteIDStrs = noteIDStrs[:limit]
	}

	// 批量查询笔记详情（优先缓存，缺失回源 MySQL）
	notes, err := s.BatchGetNotes(ctx, noteIDStrs)
	if err != nil {
		return nil, 0, false, err
	}

	// 游标 = 最后一条的 noteID
	var nextCursor int64
	if len(notes) > 0 {
		nextCursor = notes[len(notes)-1].ID
	}

	return notes, nextCursor, hasMore, nil
}

// —— 内部方法 ————————————————————————————————————————————

// getNoteFromCache 从 Redis 读取笔记详情 + 通过 UserQuerier 获取用户信息。
// 笔记缓存在 note 模块管理，用户信息由 user 模块的 UserService 内部缓存。
func (s *NoteService) getNoteFromCache(ctx context.Context, noteID int64) (*NoteDetailResponse, error) {
	noteKey := cache.NoteKey(noteID)

	// 1. 读笔记 Hash
	noteData, err := iredis.Client.HGetAll(ctx, noteKey).Result()
	if err != nil || len(noteData) == 0 {
		return nil, err
	}

	// 2. 通过 UserQuerier 获取用户信息（UserService 内部处理缓存）
	userIDStr := noteData["user_id"]
	var author *UserInfoBrief
	if userID, parseErr := strconv.ParseInt(userIDStr, 10, 64); parseErr == nil {
		author, _ = s.userQ.GetUserByID(ctx, userID)
	}

	// 3. 组装响应
	return assembleNoteDetail(noteData, author)
}

// getNoteFromDB 从 MySQL 查询笔记详情（含作者信息 + 计数），并同步回填缓存。
func (s *NoteService) getNoteFromDB(ctx context.Context, noteID int64) (*NoteDetailResponse, error) {
	var n Note
	if err := s.db.WithContext(ctx).First(&n, noteID).Error; err != nil {
		if err == gorm.ErrRecordNotFound {
			return nil, errcode.ErrNoteNotFound
		}
		return nil, errcode.ErrDB
	}

	// 笔记状态必须为已发布
	if n.Status != StatusPublished {
		return nil, errcode.ErrNoteNotFound
	}

	// 查询计数
	var nc NoteCount
	s.db.WithContext(ctx).First(&nc, noteID)

	// 查询作者信息
	author, _ := s.userQ.GetUserByID(ctx, n.UserID)

	resp := &NoteDetailResponse{
		ID:           n.ID,
		UserID:       n.UserID,
		Title:        n.Title,
		Content:      n.Content,
		Images:       []string(n.Images),
		Tags:         []string(n.Tags),
		Type:         n.Type,
		City:         n.City,
		CreatedAt:    n.CreatedAt,
		LikeCount:    nc.LikeCount,
		CollectCount: nc.CollectCount,
		CommentCount: nc.CommentCount,
		ViewCount:    uint(nc.ViewCount),
	}

	if author != nil {
		resp.AuthorUID = author.UID
		resp.AuthorNickname = author.Nickname
		resp.AuthorAvatar = author.Avatar
	}

	return resp, nil
}

// warmNoteCache 将笔记详情写入 Redis Hash 缓存（不含作者信息），TTL = 12h + 随机 0~30min。
func warmNoteCache(ctx context.Context, resp *NoteDetailResponse) {
	key := cache.NoteKey(resp.ID)
	ttl := cache.NoteTTL + time.Duration(rand.Intn(int(cache.NoteTTLJitter/time.Minute)))*time.Minute

	pipe := iredis.Client.Pipeline()
	pipe.HSet(ctx, key, map[string]interface{}{
		"id":            resp.ID,
		"user_id":       resp.UserID,
		"title":         resp.Title,
		"content":       resp.Content,
		"images":        string(mustMarshal(resp.Images)),
		"tags":          string(mustMarshal(resp.Tags)),
		"type":          resp.Type,
		"city":          resp.City,
		"created_at":    resp.CreatedAt.Format(time.RFC3339),
		"like_count":    resp.LikeCount,
		"collect_count": resp.CollectCount,
		"comment_count": resp.CommentCount,
		"view_count":    resp.ViewCount,
	})
	pipe.Expire(ctx, key, ttl)
	pipe.Exec(ctx)
}

// batchGetNotes 批量查询笔记详情：Pipeline 批量查笔记 Hash + 用户 Hash，
// 对缓存缺失的 noteID 回源 MySQL 查询并回填缓存。
func (s *NoteService) BatchGetNotes(ctx *gin.Context, noteIDs []string) ([]*NoteDetailResponse, error) {
	if len(noteIDs) == 0 {
		return nil, nil
	}

	// 1. Pipeline 批量查笔记 Hash
	pipe := iredis.Client.Pipeline()
	noteCmds := make([]*redis.MapStringStringCmd, len(noteIDs))
	for i, id := range noteIDs {
		noteCmds[i] = pipe.HGetAll(ctx, cache.NoteKey(parseID(id)))
	}
	pipe.Exec(ctx)

	// 2. 收集命中的笔记数据 + 提取 user_id
	noteDataList := make([]map[string]string, 0, len(noteIDs))
	missedIDs := make([]int64, 0)
	userIDSet := make(map[int64]bool)

	for i, cmd := range noteCmds {
		data, err := cmd.Result()
		if err != nil || len(data) == 0 {
			missedIDs = append(missedIDs, parseID(noteIDs[i]))
			continue
		}
		noteDataList = append(noteDataList, data)
		if uid, parseErr := strconv.ParseInt(data["user_id"], 10, 64); parseErr == nil {
			userIDSet[uid] = true
		}
	}

	// 3. 批量获取用户信息（UserService 内部处理缓存）
	userIDs := make([]int64, 0, len(userIDSet))
	for uid := range userIDSet {
		userIDs = append(userIDs, uid)
	}
	users, _ := s.userQ.GetUsersByIDs(ctx, userIDs)
	authorMap := make(map[int64]*UserInfoBrief, len(users))
	for _, u := range users {
		authorMap[u.ID] = u
	}

	// 4. 组装结果
	results := make([]*NoteDetailResponse, 0, len(noteDataList))
	for _, noteData := range noteDataList {
		uid, _ := strconv.ParseInt(noteData["user_id"], 10, 64)
		author := authorMap[uid]
		resp, err := assembleNoteDetail(noteData, author)
		if err != nil {
			continue
		}
		results = append(results, resp)
	}

	// 5. 缓存缺失的回源 MySQL
	if len(missedIDs) > 0 {
		dbResults, err := s.batchGetFromDB(ctx, missedIDs)
		if err != nil {
			return results, nil // 降级：返回已有的缓存结果
		}
		results = append(results, dbResults...)

		// 异步回填笔记缓存（用户缓存由 UserService 内部管理）
		go func() {
			for _, resp := range dbResults {
				warmNoteCache(context.Background(), resp)
			}
		}()
	}

	return results, nil
}

// batchGetFromDB 从 MySQL 批量查询笔记详情。
func (s *NoteService) batchGetFromDB(ctx context.Context, noteIDs []int64) ([]*NoteDetailResponse, error) {
	var notes []Note
	if err := s.db.WithContext(ctx).Where("id IN ? AND status = ?", noteIDs, StatusPublished).Find(&notes).Error; err != nil {
		return nil, errcode.ErrDB
	}
	if len(notes) == 0 {
		return nil, nil
	}

	// 批量查询计数
	var counts []NoteCount
	s.db.WithContext(ctx).Where("note_id IN ?", noteIDs).Find(&counts)
	countMap := make(map[int64]NoteCount, len(counts))
	for _, c := range counts {
		countMap[c.NoteID] = c
	}

	// 批量查询作者
	userIDs := make([]int64, 0, len(notes))
	seen := make(map[int64]bool)
	for _, n := range notes {
		if !seen[n.UserID] {
			userIDs = append(userIDs, n.UserID)
			seen[n.UserID] = true
		}
	}
	authors, _ := s.userQ.GetUsersByIDs(ctx, userIDs)
	authorMap := make(map[int64]*UserInfoBrief, len(authors))
	for _, a := range authors {
		authorMap[a.ID] = a
	}

	// 组装结果
	results := make([]*NoteDetailResponse, 0, len(notes))
	for _, n := range notes {
		nc := countMap[n.ID]
		author := authorMap[n.UserID]
		resp := &NoteDetailResponse{
			ID:           n.ID,
			UserID:       n.UserID,
			Title:        n.Title,
			Content:      n.Content,
			Images:       []string(n.Images),
			Tags:         []string(n.Tags),
			Type:         n.Type,
			City:         n.City,
			CreatedAt:    n.CreatedAt,
			LikeCount:    nc.LikeCount,
			CollectCount: nc.CollectCount,
			CommentCount: nc.CommentCount,
			ViewCount:    uint(nc.ViewCount),
		}
		if author != nil {
			resp.AuthorUID = author.UID
			resp.AuthorNickname = author.Nickname
			resp.AuthorAvatar = author.Avatar
		}
		results = append(results, resp)
	}
	return results, nil
}

// assembleNoteDetail 将笔记 Redis Hash 数据 + 用户信息组装为 NoteDetailResponse。
// author 可为 nil（用户信息获取失败时作者字段留空）。
func assembleNoteDetail(noteData map[string]string, author *UserInfoBrief) (*NoteDetailResponse, error) {
	id, _ := strconv.ParseInt(noteData["id"], 10, 64)
	userID, _ := strconv.ParseInt(noteData["user_id"], 10, 64)
	likeCount, _ := strconv.ParseUint(noteData["like_count"], 10, 32)
	collectCount, _ := strconv.ParseUint(noteData["collect_count"], 10, 32)
	commentCount, _ := strconv.ParseUint(noteData["comment_count"], 10, 32)
	viewCount, _ := strconv.ParseUint(noteData["view_count"], 10, 32)
	createdAt, _ := time.Parse(time.RFC3339, noteData["created_at"])

	var images, tags []string
	json.Unmarshal([]byte(noteData["images"]), &images)
	json.Unmarshal([]byte(noteData["tags"]), &tags)

	noteType, _ := strconv.Atoi(noteData["type"])

	resp := &NoteDetailResponse{
		ID:           id,
		UserID:       userID,
		Title:        noteData["title"],
		Content:      noteData["content"],
		Images:       images,
		Tags:         tags,
		Type:         int8(noteType),
		City:         noteData["city"],
		CreatedAt:    createdAt,
		LikeCount:    uint(likeCount),
		CollectCount: uint(collectCount),
		CommentCount: uint(commentCount),
		ViewCount:    uint(viewCount),
	}

	if author != nil {
		resp.AuthorUID = author.UID
		resp.AuthorNickname = author.Nickname
		resp.AuthorAvatar = author.Avatar
	}

	return resp, nil
}

// parseID 将字符串 ID 转为 int64。
func parseID(s string) int64 {
	id, _ := strconv.ParseInt(s, 10, 64)
	return id
}

// mustMarshal 序列化 JSON，失败时返回空数组。
func mustMarshal(v interface{}) []byte {
	data, err := json.Marshal(v)
	if err != nil {
		return []byte("[]")
	}
	return data
}
