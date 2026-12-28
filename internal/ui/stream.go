package ui

import "sort"

// SortStreamIDs sorts LLM stream block IDs for display.
func SortStreamIDs(ids []string) {
	sort.Strings(ids)
}
