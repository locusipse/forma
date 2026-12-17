package game

// Board is nine squares. This version changes the board it is given and
// reports a refused move with a bool, so the caller cannot tell why.
type Board [9]string

func PlayMove(b *Board, square int, mark string) bool {
	if square < 1 || square > 9 || b[square-1] != "" {
		return false
	}
	b[square-1] = mark
	return true
}
