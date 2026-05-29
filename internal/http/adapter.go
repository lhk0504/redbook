package http

import (
	"context"

	"redbook/internal/note"
	"redbook/internal/user"
)

// userQuerierAdapter 将 user.UserService 适配为 note.UserQuerier 接口。
// 作为依赖注入的桥梁，note 包和 user 包互不依赖。
type userQuerierAdapter struct {
	us *user.UserService
}

func (a *userQuerierAdapter) GetUserByID(ctx context.Context, id int64) (*note.UserInfoBrief, error) {
	resp, err := a.us.GetUserByID(ctx, id)
	if err != nil {
		return nil, err
	}
	if resp == nil {
		return nil, nil
	}
	return &note.UserInfoBrief{
		ID:       resp.ID,
		UID:      resp.UID,
		Nickname: resp.Nickname,
		Avatar:   resp.Avatar,
	}, nil
}

func (a *userQuerierAdapter) GetUsersByIDs(ctx context.Context, ids []int64) ([]*note.UserInfoBrief, error) {
	resps, err := a.us.GetUsersByIDs(ctx, ids)
	if err != nil {
		return nil, err
	}
	result := make([]*note.UserInfoBrief, 0, len(resps))
	for _, r := range resps {
		result = append(result, &note.UserInfoBrief{
			ID:       r.ID,
			UID:      r.UID,
			Nickname: r.Nickname,
			Avatar:   r.Avatar,
		})
	}
	return result, nil
}
