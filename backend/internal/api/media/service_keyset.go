package media

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"strings"
)

// keysetCursor is the opaque position marker returned as nextCursor and sent
// back as ?cursor= to fetch the following page. It stores the sort it was
// built for plus the last row's ordering key, so a cursor from one sort can
// never be replayed against another.
type keysetCursor struct {
	Sort    string `json:"s"`
	ID      string `json:"id"`
	Created *int64 `json:"c,omitempty"`
	Title   string `json:"t,omitempty"`
	Size    *int64 `json:"z,omitempty"`
	EffMs   *int64 `json:"e,omitempty"`
	NullEff bool   `json:"n,omitempty"`
}

func encodeKeysetCursor(c keysetCursor) string {
	b, err := json.Marshal(c)
	if err != nil {
		return ""
	}
	return base64.RawURLEncoding.EncodeToString(b)
}

func decodeKeysetCursor(s string) (*keysetCursor, bool) {
	if s == "" {
		return nil, false
	}
	raw, err := base64.RawURLEncoding.DecodeString(s)
	if err != nil {
		return nil, false
	}
	var c keysetCursor
	if err := json.Unmarshal(raw, &c); err != nil || c.ID == "" {
		return nil, false
	}
	return &c, true
}

// effectiveMs mirrors timelineEffectiveMsSQL in Go: captured_at falling back
// to created_at, normalized from epoch seconds to epoch millis.
func effectiveMs(it MediaItem) *int64 {
	v := it.CreatedAt
	if it.CapturedAt != nil {
		v = it.CapturedAt
	}
	if v == nil {
		return nil
	}
	ms := *v
	if ms < 100000000000 {
		ms *= 1000
	}
	return &ms
}

// keysetCursorFor builds the cursor pointing at item under the given sort.
func keysetCursorFor(sortName string, item MediaItem) string {
	sortName = normalizeSort(sortName)
	c := keysetCursor{Sort: sortName, ID: item.ID}
	switch sortName {
	case SortOldest, SortNewest:
		c.Created = item.CreatedAt
	case SortTitle:
		c.Title = strings.ToLower(item.Title)
		c.Created = item.CreatedAt
	case SortLargest, SortSmallest:
		size := item.Size
		c.Size = &size
		c.Created = item.CreatedAt
	case SortTimeline:
		eff := effectiveMs(item)
		if eff == nil {
			c.NullEff = true
		} else {
			c.EffMs = eff
		}
	}
	return encodeKeysetCursor(c)
}

// keysetCondition returns the WHERE fragment selecting rows strictly after the
// cursor under the given sort, with placeholders starting at startIdx.
func keysetCondition(sortName string, cur *keysetCursor, startIdx int) (string, []interface{}, bool) {
	p := func(offset int) string { return fmt.Sprintf("$%d", startIdx+offset) }
	switch normalizeSort(sortName) {
	case SortNewest:
		if cur.Created == nil {
			return "", nil, false
		}
		return fmt.Sprintf("(created_at < %s OR (created_at = %s AND id < %s))", p(0), p(0), p(1)),
			[]interface{}{*cur.Created, cur.ID}, true
	case SortOldest:
		if cur.Created == nil {
			return "", nil, false
		}
		return fmt.Sprintf("(created_at > %s OR (created_at = %s AND id > %s))", p(0), p(0), p(1)),
			[]interface{}{*cur.Created, cur.ID}, true
	case SortTitle:
		if cur.Created == nil {
			return "", nil, false
		}
		return fmt.Sprintf(`(LOWER(title) > %s
			OR (LOWER(title) = %s AND (created_at < %s OR (created_at = %s AND id < %s))))`,
				p(0), p(0), p(1), p(1), p(2)),
			[]interface{}{cur.Title, *cur.Created, cur.ID}, true
	case SortLargest:
		if cur.Size == nil || cur.Created == nil {
			return "", nil, false
		}
		return fmt.Sprintf(`(size < %s
			OR (size = %s AND (created_at < %s OR (created_at = %s AND id < %s))))`,
				p(0), p(0), p(1), p(1), p(2)),
			[]interface{}{*cur.Size, *cur.Created, cur.ID}, true
	case SortSmallest:
		if cur.Size == nil || cur.Created == nil {
			return "", nil, false
		}
		return fmt.Sprintf(`(size > %s
			OR (size = %s AND (created_at < %s OR (created_at = %s AND id < %s))))`,
				p(0), p(0), p(1), p(1), p(2)),
			[]interface{}{*cur.Size, *cur.Created, cur.ID}, true
	case SortTimeline:
		if cur.NullEff {
			return fmt.Sprintf("(%s IS NULL AND id < %s)", timelineEffectiveMsSQL, p(0)),
				[]interface{}{cur.ID}, true
		}
		if cur.EffMs == nil {
			return "", nil, false
		}
		return fmt.Sprintf(`(%[1]s < %[2]s OR %[1]s IS NULL
			OR (%[1]s = %[2]s AND id < %[3]s))`,
				timelineEffectiveMsSQL, p(0), p(1)),
			[]interface{}{*cur.EffMs, cur.ID}, true
	default:
		return "", nil, false
	}
}

// applyCursorWhere appends keyset filtering to a WHERE slice when cursor is
// valid for sortName. It returns the decoded cursor only when applied.
func applyCursorWhere(where []string, args []interface{}, sortName, cursor string) ([]string, []interface{}, *keysetCursor) {
	cur, ok := decodeKeysetCursor(cursor)
	if !ok || cur.Sort != normalizeSort(sortName) {
		return where, args, nil
	}
	cond, curArgs, ok := keysetCondition(sortName, cur, len(args)+1)
	if !ok {
		return where, args, nil
	}
	where = append(where, cond)
	args = append(args, curArgs...)
	return where, args, cur
}

// nextCursor returns the cursor for the next page, or "" when the current page
// already reached the end of the result set.
func nextCursor(sortName string, items []MediaItem, offset, total int) string {
	if len(items) == 0 || offset+len(items) >= total {
		return ""
	}
	return keysetCursorFor(sortName, items[len(items)-1])
}
