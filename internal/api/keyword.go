package api

import (
	"fmt"
	"strings"
)

type SearchFilter struct {
	Keyword     string
	Tags        []string
	ExcludeTags []string
	VAs         []string
	Circles     []string
	RateMin     string
	RateMax     string
	PriceMin    string
	PriceMax    string
	SellMin     string
	SellMax     string
	DurationMin string
	DurationMax string
	Age         string
	Lang        string
	Subtitle    int
}

func (f SearchFilter) Build() string {
	parts := make([]string, 0, 32)
	if keyword := strings.TrimSpace(f.Keyword); keyword != "" {
		parts = append(parts, keyword)
	}
	for _, tag := range f.Tags {
		if tag = strings.TrimSpace(tag); tag != "" {
			parts = append(parts, "$tag:"+tag+"$")
		}
	}
	for _, tag := range f.ExcludeTags {
		if tag = strings.TrimSpace(tag); tag != "" {
			parts = append(parts, "$-tag:"+tag+"$")
		}
	}
	for _, va := range f.VAs {
		if va = strings.TrimSpace(va); va != "" {
			parts = append(parts, "$va:"+va+"$")
		}
	}
	for _, circle := range f.Circles {
		if circle = strings.TrimSpace(circle); circle != "" {
			parts = append(parts, "$circle:"+circle+"$")
		}
	}
	parts = appendRange(parts, "rate", f.RateMin, f.RateMax)
	parts = appendRange(parts, "price", f.PriceMin, f.PriceMax)
	parts = appendRange(parts, "sell", f.SellMin, f.SellMax)
	parts = appendRange(parts, "duration", f.DurationMin, f.DurationMax)
	if f.Age != "" {
		parts = append(parts, "$age:"+f.Age+"$")
	}
	if f.Lang != "" {
		parts = append(parts, "$lang:"+f.Lang+"$")
	}
	return strings.Join(parts, " ")
}

func appendRange(parts []string, namespace, min, max string) []string {
	min = strings.TrimSpace(min)
	max = strings.TrimSpace(max)
	switch {
	case min == "" && max == "":
		return parts
	case min != "" && max != "":
		return append(parts, fmt.Sprintf("$%s:%s-%s$", namespace, min, max))
	case min != "":
		return append(parts, fmt.Sprintf("$%s:%s-$", namespace, min))
	default:
		return append(parts, fmt.Sprintf("$%s:-%s$", namespace, max))
	}
}

func (f SearchFilter) Active() int {
	count := 0
	if strings.TrimSpace(f.Keyword) != "" {
		count++
	}
	count += len(f.Tags) + len(f.ExcludeTags) + len(f.VAs) + len(f.Circles)
	for _, pair := range [][2]string{
		{f.RateMin, f.RateMax}, {f.PriceMin, f.PriceMax},
		{f.SellMin, f.SellMax}, {f.DurationMin, f.DurationMax},
	} {
		if pair[0] != "" || pair[1] != "" {
			count++
		}
	}
	if f.Age != "" {
		count++
	}
	if f.Lang != "" {
		count++
	}
	if f.Subtitle != 0 {
		count++
	}
	return count
}

func (f SearchFilter) Summary() string {
	var parts []string
	if f.Keyword != "" {
		parts = append(parts, f.Keyword)
	}
	if len(f.Tags) > 0 {
		parts = append(parts, "标签:"+strings.Join(f.Tags, ","))
	}
	if len(f.ExcludeTags) > 0 {
		parts = append(parts, "排除:"+strings.Join(f.ExcludeTags, ","))
	}
	if len(f.VAs) > 0 {
		parts = append(parts, "声优:"+strings.Join(f.VAs, ","))
	}
	if len(f.Circles) > 0 {
		parts = append(parts, "社团:"+strings.Join(f.Circles, ","))
	}
	if f.RateMin != "" || f.RateMax != "" {
		parts = append(parts, "评分:"+f.RateMin+"-"+f.RateMax)
	}
	if f.PriceMin != "" || f.PriceMax != "" {
		parts = append(parts, "价格:"+f.PriceMin+"-"+f.PriceMax)
	}
	if f.SellMin != "" || f.SellMax != "" {
		parts = append(parts, "销量:"+f.SellMin+"-"+f.SellMax)
	}
	if f.DurationMin != "" || f.DurationMax != "" {
		parts = append(parts, "时长:"+f.DurationMin+"-"+f.DurationMax)
	}
	if f.Age != "" {
		parts = append(parts, "年龄:"+f.Age)
	}
	if f.Lang != "" {
		parts = append(parts, "语言:"+f.Lang)
	}
	if f.Subtitle != 0 {
		parts = append(parts, "字幕:"+map[int]string{1: "有", 2: "无"}[f.Subtitle])
	}
	if len(parts) == 0 {
		return "无过滤条件"
	}
	return strings.Join(parts, " · ")
}
