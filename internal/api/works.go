package api

import (
	"context"
	"fmt"
	"net/url"
	"strings"
)

func (c *Client) ListWorks(ctx context.Context, q WorkQuery) (WorkPage, error) {
	var page WorkPage
	if q.needsPost() {
		err := c.Post(ctx, "works", q.Body(), &page, true)
		return page, err
	}
	err := c.Get(ctx, "works", q.Params(), &page, true)
	return page, err
}

func (c *Client) WorkInfo(ctx context.Context, id uint32) (Work, error) {
	var work Work
	err := c.GetAnonymous(ctx, fmt.Sprintf("workInfo/%d", id), NewParams(), &work)
	return work, err
}

func (c *Client) WorkDetail(ctx context.Context, id uint32) (Work, error) {
	var work Work
	err := c.Get(ctx, fmt.Sprintf("work/%d", id), NewParams(), &work, true)
	return work, err
}

func (c *Client) Tracks(ctx context.Context, id uint32) ([]TrackNode, error) {
	var nodes []TrackNode
	err := c.Get(ctx, fmt.Sprintf("tracks/%d", id), NewParams().Set("v", 2), &nodes, c.HasToken())
	return nodes, err
}

func (c *Client) Search(ctx context.Context, keyword string, q WorkQuery) (WorkPage, error) {
	var page WorkPage
	if len(q.LocalSubtitledWorks) > 0 || len(keyword) > 500 {
		body := q.Body()
		body["keyword"] = keyword
		body["includeTranslationWorks"] = true
		err := c.Post(ctx, "search/", body, &page, true)
		return page, err
	}
	params := q.Params().Set("includeTranslationWorks", "true")
	err := c.Get(ctx, "search/"+escapeKeyword(keyword), params, &page, true)
	return page, err
}

func escapeKeyword(keyword string) string {
	var b strings.Builder
	for _, r := range keyword {
		switch r {
		case 'A', 'B', 'C', 'D', 'E', 'F', 'G', 'H', 'I', 'J', 'K', 'L', 'M',
			'N', 'O', 'P', 'Q', 'R', 'S', 'T', 'U', 'V', 'W', 'X', 'Y', 'Z',
			'a', 'b', 'c', 'd', 'e', 'f', 'g', 'h', 'i', 'j', 'k', 'l', 'm',
			'n', 'o', 'p', 'q', 'r', 's', 't', 'u', 'v', 'w', 'x', 'y', 'z',
			'0', '1', '2', '3', '4', '5', '6', '7', '8', '9', '-', '.', '_', '~',
			'!', '*', '\'', '(', ')':
			b.WriteRune(r)
		default:
			b.WriteString(url.PathEscape(string(r)))
		}
	}
	return b.String()
}

func (c *Client) CoverURL(id uint32, kind string) string {
	if kind == "" {
		kind = "main"
	}
	return fmt.Sprintf("%s/api/cover/%d.jpg?type=%s", c.media, id, url.QueryEscape(kind))
}

func (c *Client) StreamURL(hash string) string {
	return fmt.Sprintf("%s/api/media/stream/%s?token=%s", c.media, hash, url.QueryEscape(c.Token()))
}

func (c *Client) DownloadURL(hash string) string {
	return fmt.Sprintf("%s/api/media/download/%s?token=%s", c.media, hash, url.QueryEscape(c.Token()))
}

func (c *Client) FetchCover(ctx context.Context, id uint32) ([]byte, error) {
	return c.GetBytes(ctx, c.CoverURL(id, "main"))
}
