package comment

import (
	"context"
	"fmt"
	"time"

	"redbook/internal/pkg/mongodb"
	"redbook/internal/pkg/snowflake"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

type CommentRepository struct {
	coll *mongo.Collection
}

func NewCommentRepository() *CommentRepository {
	return &CommentRepository{coll: mongodb.DB.Collection("comments")}
}

func (r *CommentRepository) Create(ctx context.Context, c *Comment) error {
	_, err := r.coll.InsertOne(ctx, c)
	return err
}

func (r *CommentRepository) GetByID(ctx context.Context, id string) (*Comment, error) {
	var c Comment
	err := r.coll.FindOne(ctx, bson.M{"_id": id, "status": 1}).Decode(&c)
	if err == mongo.ErrNoDocuments {
		return nil, nil
	}
	return &c, err
}

func (r *CommentRepository) ListByNoteID(ctx context.Context, noteID int64, cursor string, limit int) ([]Comment, error) {
	filter := bson.M{"note_id": noteID, "parent_id": 0, "status": 1}
	if cursor != "" {
		lastComment, err := r.GetByID(ctx, cursor)
		if err == nil && lastComment != nil {
			filter["created_at"] = bson.M{"$lt": lastComment.CreatedAt}
		}
	}
	opts := options.Find().SetSort(bson.D{{Key: "created_at", Value: -1}}).SetLimit(int64(limit + 1))
	cur, err := r.coll.Find(ctx, filter, opts)
	if err != nil {
		return nil, err
	}
	defer cur.Close(ctx)
	var comments []Comment
	return comments, cur.All(ctx, &comments)
}

func (r *CommentRepository) ListByParentID(ctx context.Context, parentID int64, cursor string, limit int) ([]Comment, error) {
	filter := bson.M{"parent_id": parentID, "status": 1}
	if cursor != "" {
		lastComment, err := r.GetByID(ctx, cursor)
		if err == nil && lastComment != nil {
			filter["created_at"] = bson.M{"$gt": lastComment.CreatedAt}
		}
	}
	opts := options.Find().SetSort(bson.D{{Key: "created_at", Value: 1}}).SetLimit(int64(limit + 1))
	cur, err := r.coll.Find(ctx, filter, opts)
	if err != nil {
		return nil, err
	}
	defer cur.Close(ctx)
	var comments []Comment
	return comments, cur.All(ctx, &comments)
}

func (r *CommentRepository) SoftDelete(ctx context.Context, id string, userID int64) error {
	result, err := r.coll.UpdateOne(ctx,
		bson.M{"_id": id, "user_id": userID, "status": 1},
		bson.M{"$set": bson.M{"status": 2, "updated_at": time.Now()}},
	)
	if err != nil {
		return err
	}
	if result.MatchedCount == 0 {
		return mongo.ErrNoDocuments
	}
	return nil
}

func (r *CommentRepository) CreateIndexes(ctx context.Context) error {
	indexes := []mongo.IndexModel{
		{Keys: bson.D{{Key: "note_id", Value: 1}, {Key: "parent_id", Value: 1}, {Key: "created_at", Value: -1}}},
		{Keys: bson.D{{Key: "user_id", Value: 1}, {Key: "created_at", Value: -1}}},
		{Keys: bson.D{{Key: "parent_id", Value: 1}, {Key: "created_at", Value: 1}}},
	}
	_, err := r.coll.Indexes().CreateMany(ctx, indexes)
	return err
}

func NewComment(noteID, userID, parentID, replyTo, replyUID int64, content string) *Comment {
	now := time.Now()
	return &Comment{
		ID:        fmt.Sprintf("%d", snowflake.GenID()),
		NoteID:    noteID,
		UserID:    userID,
		ParentID:  parentID,
		ReplyTo:   replyTo,
		ReplyUID:  replyUID,
		Content:   content,
		Status:    1,
		LikeCount: 0,
		CreatedAt: now,
		UpdatedAt: now,
	}
}
