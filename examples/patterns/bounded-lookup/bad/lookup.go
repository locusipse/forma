package lookup

import "strings"

// Find returns every title that contains the query. It takes no limit, an
// empty query matches everything, and the order is whatever the input had.
func Find(titles []string, query string) []string {
	var found []string
	for _, t := range titles {
		if strings.Contains(t, query) {
			found = append(found, t)
		}
	}
	return found
}
