package media

import "strings"

// Supported library sort orders. The handler normalizes unknown values to
// newest so the ORDER BY fragment can never come from user input directly.
const (
	SortNewest   = "newest"
	SortOldest   = "oldest"
	SortTitle    = "title"
	SortLargest  = "largest"
	SortSmallest = "smallest"
	SortTimeline = "timeline"
)

func normalizeSort(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case SortOldest:
		return SortOldest
	case SortTitle:
		return SortTitle
	case SortLargest:
		return SortLargest
	case SortSmallest:
		return SortSmallest
	case SortTimeline:
		return SortTimeline
	default:
		return SortNewest
	}
}

// listOrderBy maps a validated sort name to a fixed SQL ORDER BY fragment.
func listOrderBy(sort string) string {
	switch normalizeSort(sort) {
	case SortOldest:
		return "created_at ASC, id ASC"
	case SortTitle:
		return "LOWER(title) ASC, created_at DESC, id DESC"
	case SortLargest:
		return "size DESC, created_at DESC, id DESC"
	case SortSmallest:
		return "size ASC, created_at DESC, id DESC"
	case SortTimeline:
		return timelineEffectiveMsSQL + " DESC NULLS LAST, id DESC"
	default:
		return "created_at DESC, id DESC"
	}
}
