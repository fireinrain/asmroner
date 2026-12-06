package api

import "context"

func (c *Client) Popular(ctx context.Context, keyword string, page, pageSize int) (WorkPage, error) {
	body := map[string]any{
		"keyword":             keyword,
		"page":                page,
		"pageSize":            pageSize,
		"subtitle":            0,
		"localSubtitledWorks": []uint32{},
		"withPlaylistStatus":  []string{},
	}
	var works WorkPage
	err := c.Post(ctx, "recommender/popular", body, &works, true)
	return works, err
}

func (c *Client) RecommendForUser(ctx context.Context, uuid, keyword string, page, pageSize int) (WorkPage, error) {
	body := map[string]any{
		"keyword":             keyword,
		"recommenderUuid":     uuid,
		"page":                page,
		"pageSize":            pageSize,
		"subtitle":            0,
		"localSubtitledWorks": []uint32{},
		"withPlaylistStatus":  []string{},
	}
	var works WorkPage
	err := c.Post(ctx, "recommender/recommend-for-user", body, &works, true)
	return works, err
}

func (c *Client) ItemNeighbors(ctx context.Context, itemID uint32, keyword string) (WorkPage, error) {
	body := map[string]any{
		"keyword":             keyword,
		"itemId":              itemID,
		"localSubtitledWorks": []uint32{},
		"withPlaylistStatus":  []string{},
	}
	var works WorkPage
	err := c.Post(ctx, "recommender/item-neighbors", body, &works, true)
	return works, err
}

func (c *Client) Feedback(ctx context.Context, workID uint32, event string) error {
	body := map[string]any{
		"workID": workID,
		"event":  event,
	}
	return c.Post(ctx, "recommender/feedback", body, nil, true)
}
