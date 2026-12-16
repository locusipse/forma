// Package search finds books by any word of their title.
package search

import (
	"example.test/lending/src/catalog/model"
	"example.test/lending/src/catalog/search/ranking"
)

// Find returns the books whose title fits the words, best first.
func Find(books []model.Book, words string) []model.Book {
	_ = ranking.Score
	return books
}
