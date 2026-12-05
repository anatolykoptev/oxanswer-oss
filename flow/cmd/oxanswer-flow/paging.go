package main

import (
	"fmt"
	"strings"
)

const defaultPageLimit = 20

func pageList(items []any, offset, limit int) ([]any, int, error) {
	if offset < 0 {
		return nil, 0, fmt.Errorf("offset must be >= 0")
	}
	if limit < 0 {
		return nil, 0, fmt.Errorf("limit must be >= 0")
	}
	if limit == 0 {
		limit = defaultPageLimit
	}
	if limit > 100 {
		limit = 100
	}
	if offset >= len(items) {
		return []any{}, offset, nil
	}
	end := offset + limit
	if end > len(items) {
		end = len(items)
	}
	return items[offset:end], end, nil
}

func pageText(s string, offset, limit int) (string, int, int, error) {
	if offset < 0 {
		return "", 0, 0, fmt.Errorf("offset must be >= 0")
	}
	if limit < 0 {
		return "", 0, 0, fmt.Errorf("limit must be >= 0")
	}
	lines := strings.Split(s, "\n")
	if offset >= len(lines) {
		return "", offset, len(lines), nil
	}
	end := len(lines)
	if limit > 0 && offset+limit < end {
		end = offset + limit
	}
	return strings.Join(lines[offset:end], "\n"), end, len(lines), nil
}
