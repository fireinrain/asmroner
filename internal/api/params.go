package api

import (
	"fmt"
	"net/url"
	"strconv"
	"strings"
)

type Params struct {
	pairs []paramPair
}

type paramPair struct {
	key   string
	value string
}

func NewParams() Params { return Params{} }

func (p Params) Set(key string, value any) Params {
	s := formatValue(value)
	for i := range p.pairs {
		if p.pairs[i].key == key {
			p.pairs[i].value = s
			return p
		}
	}
	p.pairs = append(p.pairs, paramPair{key: key, value: s})
	return p
}

func (p Params) SetOpt(key string, value any, ok bool) Params {
	if !ok {
		return p
	}
	return p.Set(key, value)
}

func (p Params) Add(key, value string) Params {
	p.pairs = append(p.pairs, paramPair{key: key, value: value})
	return p
}

func (p Params) Encode() string {
	var b strings.Builder
	for _, pair := range p.pairs {
		if b.Len() > 0 {
			b.WriteByte('&')
		}
		b.WriteString(url.QueryEscape(pair.key))
		b.WriteByte('=')
		b.WriteString(url.QueryEscape(pair.value))
	}
	return b.String()
}

func (p Params) Empty() bool { return len(p.pairs) == 0 }

func formatValue(v any) string {
	switch value := v.(type) {
	case string:
		return value
	case bool:
		if value {
			return "true"
		}
		return "false"
	case int:
		return strconv.Itoa(value)
	case int64:
		return strconv.FormatInt(value, 10)
	case uint32:
		return strconv.FormatUint(uint64(value), 10)
	case uint64:
		return strconv.FormatUint(value, 10)
	case float64:
		return strconv.FormatFloat(value, 'f', -1, 64)
	case fmt.Stringer:
		return value.String()
	default:
		return fmt.Sprint(value)
	}
}
