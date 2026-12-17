package game

import "errors"

// Move is one mark placed on the board: which square, and whose mark.
type Move struct {
	Square int    // one to nine
	Mark   string // "X" or "O"
}

// ErrNothingToUndo is returned by Undo when no move has been made.
var ErrNothingToUndo = errors.New("game: nothing to undo")

// Game holds the moves played so far, oldest first.
type Game struct {
	Moves []Move
}

// Undo takes back the last move and returns it. It fails with
// ErrNothingToUndo on a game with no moves, and changes nothing then.
func (g *Game) Undo() (Move, error) {
	if len(g.Moves) == 0 {
		return Move{}, ErrNothingToUndo
	}
	last := g.Moves[len(g.Moves)-1]
	g.Moves = g.Moves[:len(g.Moves)-1]
	return last, nil
}
