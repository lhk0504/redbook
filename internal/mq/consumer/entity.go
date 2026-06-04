package consumer

import "time"

// TimePush time_push实体
// NoteId和TaskId作为唯一索引进行幂等消费
type TimePush struct {
	UserId     int64     `json:"user_id"`
	NoteId     int64     `json:"note_id"`
	TaskId     int       `json:"task_id"`
	Fans       []int64   `json:"fans"`
	LastFanId  int64     `json:"last_fan_id"`
	CreateTime time.Time `json:"create_time"`
}
