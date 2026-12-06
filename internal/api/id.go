package api

import (
	"fmt"
	"strconv"
	"strings"
)

const prefixOffset = 100000000

func ParseWorkID(raw string) (uint32, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return 0, fmt.Errorf("empty work id")
	}
	upper := strings.ToUpper(trimmed)
	prefix := "RJ"
	digits := upper
	switch {
	case strings.HasPrefix(upper, "RJ"):
		digits = upper[2:]
	case strings.HasPrefix(upper, "VJ"):
		prefix = "VJ"
		digits = upper[2:]
	case strings.HasPrefix(upper, "BJ"):
		prefix = "BJ"
		digits = upper[2:]
	default:
		if embedded, ok := findEmbeddedID(upper); ok {
			return ParseWorkID(embedded)
		}
	}
	digits = strings.TrimLeft(digits, "-_ ")
	if digits == "" {
		return 0, fmt.Errorf("invalid work id %q", raw)
	}
	number, err := strconv.ParseUint(digits, 10, 32)
	if err != nil {
		return 0, fmt.Errorf("invalid work id %q", raw)
	}
	id := uint32(number)
	if id == 0 {
		return 0, fmt.Errorf("invalid work id %q", raw)
	}
	switch prefix {
	case "VJ":
		id += 3 * prefixOffset
	case "BJ":
		id += 4 * prefixOffset
	}
	return id, nil
}

func findEmbeddedID(raw string) (string, bool) {
	for _, prefix := range []string{"RJ", "VJ", "BJ"} {
		index := strings.Index(raw, prefix)
		if index < 0 {
			continue
		}
		rest := raw[index+2:]
		length := 0
		for length < len(rest) && rest[length] >= '0' && rest[length] <= '9' {
			length++
		}
		if length >= 4 {
			return raw[index : index+2+length], true
		}
	}
	return "", false
}

func FormatWorkID(id uint32) string {
	prefix := "RJ"
	switch id / prefixOffset {
	case 3:
		prefix = "VJ"
	case 4:
		prefix = "BJ"
	}
	suffix := id % prefixOffset
	text := strconv.FormatUint(uint64(suffix), 10)
	for len(text) < 6 {
		text = "0" + text
	}
	if len(text) == 7 {
		text = "0" + text
	}
	return prefix + text
}

func IsLocalWorkID(id uint32) bool {
	return id < prefixOffset
}
