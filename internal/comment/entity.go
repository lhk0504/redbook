package comment

import "time"

type Comment struct {
	ID        string    `bson:"_id"        json:"id"`
	NoteID    int64     `bson:"note_id"    json:"note_id"`
	UserID    int64     `bson:"user_id"    json:"user_id"`
	ParentID  int64     `bson:"parent_id"  json:"parent_id"`
	ReplyTo   int64     `bson:"reply_to"   json:"reply_to"`
	ReplyUID  int64     `bson:"reply_uid"  json:"reply_uid"`
	Content   string    `bson:"content"    json:"content"`
	Status    int8      `bson:"status"     json:"status"`
	LikeCount int64     `bson:"like_count" json:"like_count"`
	CreatedAt time.Time `bson:"created_at" json:"created_at"`
	UpdatedAt time.Time `bson:"updated_at" json:"updated_at"`
}
