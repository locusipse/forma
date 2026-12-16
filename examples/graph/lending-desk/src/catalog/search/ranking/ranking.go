// Package ranking orders the books a search found.
package ranking

// Score is how well a title fits the words searched for.
func Score(title, words string) int { return len(title) - len(words) }
