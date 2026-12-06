package api

import "context"

func (c *Client) Playlists(ctx context.Context, page, pageSize int, filter string) (PlaylistPage, error) {
	if filter == "" {
		filter = "all"
	}
	params := NewParams().Set("page", page).Set("pageSize", pageSize).Set("filterBy", filter)
	var result PlaylistPage
	err := c.Get(ctx, "playlist/get-playlists", params, &result, true)
	return result, err
}

func (c *Client) PlaylistMetadata(ctx context.Context, id string) (PlaylistMetadata, error) {
	var meta PlaylistMetadata
	err := c.Get(ctx, "playlist/get-playlist-metadata", NewParams().Set("id", id), &meta, true)
	return meta, err
}

func (c *Client) PlaylistWorks(ctx context.Context, id string, page, pageSize int) (PlaylistWorks, error) {
	params := NewParams().Set("id", id).Set("page", page).Set("pageSize", pageSize)
	var works PlaylistWorks
	err := c.Get(ctx, "playlist/get-playlist-works", params, &works, true)
	return works, err
}

func (c *Client) PlaylistWorksByKeyword(ctx context.Context, id, keyword string, page, pageSize int, order SortOrder, sort SortDirection) (PlaylistWorks, error) {
	body := map[string]any{
		"id":                      id,
		"keyword":                 keyword,
		"page":                    page,
		"pageSize":                pageSize,
		"orderBy":                 string(order),
		"sort":                    string(sort),
		"subtitlesOnly":           false,
		"localSubtitledWorks":     []uint32{},
		"includeTranslationWorks": true,
	}
	var works PlaylistWorks
	err := c.Post(ctx, "playlist/get-playlist-works-by-keyword", body, &works, true)
	return works, err
}

func (c *Client) CreatePlaylist(ctx context.Context, name, description string, privacy uint8, works []uint32) (string, error) {
	body := map[string]any{
		"name":        name,
		"description": description,
		"privacy":     privacy,
		"locale":      "zh-CN",
		"works":       works,
	}
	var resp struct {
		ID      string `json:"id"`
		Message string `json:"message"`
	}
	err := c.Post(ctx, "playlist/create-playlist", body, &resp, true)
	return resp.ID, err
}

func (c *Client) EditPlaylist(ctx context.Context, id, name, description string, privacy uint8) error {
	body := map[string]any{
		"id": id,
		"data": map[string]any{
			"name":        name,
			"description": description,
			"privacy":     privacy,
		},
	}
	return c.Post(ctx, "playlist/edit-playlist-metadata", body, nil, true)
}

func (c *Client) DeletePlaylist(ctx context.Context, id string) error {
	return c.Post(ctx, "playlist/delete-playlist", map[string]any{"id": id}, nil, true)
}

func (c *Client) AddPlaylistWorks(ctx context.Context, id string, works []uint32) error {
	return c.Post(ctx, "playlist/add-works-to-playlist", map[string]any{"id": id, "works": works}, nil, true)
}

func (c *Client) RemovePlaylistWorks(ctx context.Context, id string, works []uint32) error {
	return c.Post(ctx, "playlist/remove-works-from-playlist", map[string]any{"id": id, "works": works}, nil, true)
}

func (c *Client) LikePlaylist(ctx context.Context, id string) error {
	return c.Post(ctx, "playlist/like-playlist", map[string]any{"id": id}, nil, true)
}

func (c *Client) UnlikePlaylist(ctx context.Context, id string) error {
	return c.Post(ctx, "playlist/remove-like-playlist", map[string]any{"id": id}, nil, true)
}

func (c *Client) PlaylistLikedStatus(ctx context.Context, id string) (bool, error) {
	var status struct {
		Liked bool `json:"liked"`
	}
	err := c.Get(ctx, "playlist/get-liked-status", NewParams().Set("id", id), &status, true)
	return status.Liked, err
}

func (c *Client) DefaultMarkTargetPlaylist(ctx context.Context) (Playlist, error) {
	var playlist Playlist
	err := c.Get(ctx, "playlist/get-default-mark-target-playlist", NewParams(), &playlist, true)
	return playlist, err
}

func (c *Client) WorkExistStatus(ctx context.Context, workID uint32, page, pageSize int) (PlaylistPage, error) {
	params := NewParams().
		Set("workID", workID).
		Set("page", page).
		Set("pageSize", pageSize).
		Set("version", 2)
	var result PlaylistPage
	err := c.Get(ctx, "playlist/get-work-exist-status-in-my-playlists", params, &result, true)
	return result, err
}
