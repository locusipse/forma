package game

import "errors"

// Board is nine squares, each "", "X" or "O". It is a value: no function of
// this package changes a Board it is given.
type Board [9]string

// ErrTaken and ErrOutOfRange are the only ways PlayMove refuses a move.
var (
	ErrTaken      = errors.New("game: square is taken")
	ErrOutOfRange = errors.New("game: square is not from one to nine")
)

// PlayMove returns the board after mark is placed on square (one to nine).
// The board it was given is left as it was. A refused move returns that same
// board and one of the two errors above.
func PlayMove(b Board, square int, mark string) (Board, error) {
	if square < 1 || square > 9 {
		return b, ErrOutOfRange
	}
	if b[square-1] != "" {
		return b, ErrTaken
	}
	next := b
	next[square-1] = mark
	return next, nil
}
