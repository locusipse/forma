// Package loans keeps who has which copy.
package loans

import "example.test/lending/src/catalog/search"

// Borrow lends the first copy of a book that is held.
func Borrow(title string) bool { return len(search.Find(nil, title)) > 0 }
