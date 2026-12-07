package api

import "context"

func (c *Client) Reviews(ctx context.Context, page, pageSize int, filter string) (WorkPage, error) {
	params := NewParams().
		Set("order", "updated_at").
		Set("sort", "desc").
		Set("page", page).
		Set("pageSize", pageSize)
	if filter != "" {
		params = params.Set("filter", filter)
	}
	var works WorkPage
	err := c.Get(ctx, "review", params, &works, true)
	return works, err
}

type ReviewUpdate struct {
	WorkID     uint32    `json:"work_id"`
	Rating     *uint8    `json:"rating"`
	ReviewText *string   `json:"review_text"`
	Progress   *Progress `json:"progress"`
}

func (c *Client) UpdateReview(ctx context.Context, update ReviewUpdate) error {
	return c.Put(ctx, "review", NewParams().Set("starOnly", "false"), update, nil, true)
}

func (c *Client) DeleteReview(ctx context.Context, workID uint32) error {
	return c.Delete(ctx, "review", NewParams().Set("work_id", workID), nil, true)
}
