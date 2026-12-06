package api

import (
	"strings"
	"testing"
)

func TestSearchFilterBuild(t *testing.T) {
	filter := SearchFilter{
		Keyword:     "耳语",
		Tags:        []string{"舔耳", "ASMR"},
		ExcludeTags: []string{"动态"},
		VAs:         []string{"花泽香菜"},
		Circles:     []string{"example"},
		RateMin:     "4",
		RateMax:     "5",
		PriceMin:    "0",
		PriceMax:    "100",
		Age:         "adult",
		Lang:        "JPN",
	}
	built := filter.Build()
	for _, part := range []string{
		"耳语",
		"$tag:舔耳$",
		"$tag:ASMR$",
		"$-tag:动态$",
		"$va:花泽香菜$",
		"$circle:example$",
		"$rate:4-5$",
		"$price:0-100$",
		"$age:adult$",
		"$lang:JPN$",
	} {
		if !strings.Contains(built, part) {
			t.Fatalf("filter build missing %q in %q", part, built)
		}
	}
}

func TestSearchFilterRangeOpenEnded(t *testing.T) {
	filter := SearchFilter{RateMin: "4", SellMax: "1000"}
	built := filter.Build()
	if !strings.Contains(built, "$rate:4-$") {
		t.Fatalf("expected open upper bound, got %q", built)
	}
	if !strings.Contains(built, "$sell:-1000$") {
		t.Fatalf("expected open lower bound, got %q", built)
	}
}

func TestWorkQueryParams(t *testing.T) {
	query := DefaultWorkQuery()
	params := query.Params().Encode()
	for _, part := range []string{"order=create_date", "sort=desc", "page=1", "pageSize=24"} {
		if !strings.Contains(params, part) {
			t.Fatalf("params missing %q in %q", part, params)
		}
	}
}

func TestSortLabels(t *testing.T) {
	if SortLabel(SortRating) == "" {
		t.Fatal("rating label should not be empty")
	}
	if SortLabel(SortOrder("unknown")) != "unknown" {
		t.Fatal("unknown order should fall back to raw value")
	}
}
