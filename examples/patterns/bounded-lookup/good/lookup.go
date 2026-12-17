package lookup

import (
	"errors"
	"sort"
	"strings"
)

// ErrEmptyQuery is what Find fails with when the query has no text.
var ErrEmptyQuery = errors.New("lookup: empty query")

// Find returns the titles that contain the query, in alphabetical order, and
// never more than limit of them.
func Find(titles []string, query string, limit int) ([]string, error) {
	if strings.TrimSpace(query) == "" {
		return nil, ErrEmptyQuery
	}
	var found []string
	for _, t := range titles {
		if strings.Contains(strings.ToLower(t), strings.ToLower(query)) {
			found = append(found, t)
		}
	}
	sort.Strings(found)
	if len(found) > limit {
		found = found[:limit]
	}
	return found, nil
}
