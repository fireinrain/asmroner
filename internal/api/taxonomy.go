package api

import (
	"context"
	"fmt"
	"net/url"
)

func (c *Client) Tags(ctx context.Context) ([]Tag, error) {
	var tags []Tag
	err := c.GetAnonymous(ctx, "tags/", NewParams(), &tags)
	return tags, err
}

func (c *Client) TagWorks(ctx context.Context, id uint32, q WorkQuery) (WorkPage, error) {
	var page WorkPage
	err := c.GetAnonymous(ctx, fmt.Sprintf("tags/%d/works", id), q.Params(), &page)
	return page, err
}

func (c *Client) Circles(ctx context.Context) ([]Circle, error) {
	var circles []Circle
	err := c.GetAnonymous(ctx, "circles/", NewParams(), &circles)
	return circles, err
}

func (c *Client) CircleWorks(ctx context.Context, id string, q WorkQuery) (WorkPage, error) {
	var page WorkPage
	err := c.GetAnonymous(ctx, "circles/"+url.PathEscape(id)+"/works", q.Params(), &page)
	return page, err
}

func (c *Client) Vas(ctx context.Context) ([]Va, error) {
	var vas []Va
	err := c.GetAnonymous(ctx, "vas/", NewParams(), &vas)
	return vas, err
}

func (c *Client) VaWorks(ctx context.Context, id string, q WorkQuery) (WorkPage, error) {
	var page WorkPage
	err := c.GetAnonymous(ctx, "vas/"+url.PathEscape(id)+"/works", q.Params(), &page)
	return page, err
}

func (c *Client) VoteTag(ctx context.Context, workID, tagID uint32, up bool) error {
	status := 1
	if !up {
		status = 2
	}
	return c.Post(ctx, "vote/vote-work-tag", map[string]any{
		"workID": workID,
		"tagID":  tagID,
		"status": status,
	}, nil, true)
}

func (c *Client) AttachTags(ctx context.Context, workID uint32, tagIDs []uint32) error {
	return c.Post(ctx, "vote/attach-tags-to-work", map[string]any{
		"tagIDs": tagIDs,
		"workID": workID,
	}, nil, true)
}
