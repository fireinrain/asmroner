package api

type SortOrder string

const (
	SortRelease     SortOrder = "release"
	SortCreateDate  SortOrder = "create_date"
	SortRating      SortOrder = "rating"
	SortDLCount     SortOrder = "dl_count"
	SortPrice       SortOrder = "price"
	SortRateAverage SortOrder = "rate_average_2dp"
	SortReviewCount SortOrder = "review_count"
	SortID          SortOrder = "id"
	SortNSFW        SortOrder = "nsfw"
	SortRandom      SortOrder = "random"
	SortBetterRand  SortOrder = "betterRandom"
)

type SortDirection string

const (
	SortAsc  SortDirection = "asc"
	SortDesc SortDirection = "desc"
)

type SortOption struct {
	Order SortOrder
	Label string
}

func SortOptions() []SortOption {
	return []SortOption{
		{SortCreateDate, "最新收录"},
		{SortRelease, "发售日期"},
		{SortRating, "评分"},
		{SortDLCount, "销量"},
		{SortReviewCount, "评价数"},
		{SortPrice, "价格"},
		{SortRateAverage, "平均星级"},
		{SortRandom, "随机"},
		{SortBetterRand, "稳定随机"},
		{SortID, "ID"},
	}
}

func SortLabel(order SortOrder) string {
	for _, option := range SortOptions() {
		if option.Order == order {
			return option.Label
		}
	}
	return string(order)
}

type WorkQuery struct {
	Order               SortOrder
	Sort                SortDirection
	Page                int
	PageSize            int
	Seed                uint64
	Subtitle            int
	LocalSubtitledWorks []uint32
	WithPlaylistStatus  []string
}

func DefaultWorkQuery() WorkQuery {
	return WorkQuery{Order: SortCreateDate, Sort: SortDesc, Page: 1, PageSize: 24}
}

func (q WorkQuery) Params() Params {
	p := NewParams()
	if q.Order != "" {
		p = p.Set("order", string(q.Order))
	}
	if q.Sort != "" {
		p = p.Set("sort", string(q.Sort))
	}
	if q.Page > 0 {
		p = p.Set("page", q.Page)
	}
	if q.PageSize > 0 {
		p = p.Set("pageSize", q.PageSize)
	}
	if q.Seed > 0 {
		p = p.Set("seed", q.Seed)
	}
	if q.Subtitle > 0 {
		p = p.Set("subtitle", q.Subtitle)
	}
	for _, id := range q.WithPlaylistStatus {
		p = p.Add("withPlaylistStatus", id)
	}
	return p
}

func (q WorkQuery) Body() map[string]any {
	body := map[string]any{
		"localSubtitledWorks": q.LocalSubtitledWorks,
		"withPlaylistStatus":  q.WithPlaylistStatus,
	}
	if q.Order != "" {
		body["order"] = string(q.Order)
	}
	if q.Sort != "" {
		body["sort"] = string(q.Sort)
	}
	if q.Page > 0 {
		body["page"] = q.Page
	}
	if q.PageSize > 0 {
		body["pageSize"] = q.PageSize
	}
	if q.Seed > 0 {
		body["seed"] = q.Seed
	}
	if q.Subtitle > 0 {
		body["subtitle"] = q.Subtitle
	}
	return body
}

func (q WorkQuery) needsPost() bool {
	return len(q.LocalSubtitledWorks) > 0
}
