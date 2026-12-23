package game

import (
	"strconv"
	"strings"
)

// The checkers table calls a move finder that shipped as a separate program library. This one
// follows the rules in the table's own scripts: the engine's men are positive and move down the
// board, the player's are negative, jumps must be taken, and a move that crowns a man ends there.

type checkersBoard [64]int8

type checkersStep struct{ row, column, direction int8 }

// checkersSteps lists the row and column change of each move digit, 1 to 8: the jumps, then the steps.
var checkersSteps = [8][2]int8{{-2, 2}, {2, 2}, {2, -2}, {-2, -2}, {-1, 1}, {1, 1}, {1, -1}, {-1, -1}}

const checkersWon = 10000

func parseCheckersBoard(text string) (board checkersBoard) {
	for index, field := range strings.Fields(text) {
		if index < len(board) {
			value, _ := strconv.Atoi(field)
			board[index] = int8(value)
		}
	}
	return board
}

func (b *checkersBoard) legal(step checkersStep) bool {
	piece, delta := b[step.row*8+step.column], checkersSteps[step.direction-1]
	row, column := step.row+delta[0], step.column+delta[1]
	if piece == 0 || row < 0 || row > 7 || column < 0 || column > 7 || b[row*8+column] != 0 {
		return false
	}
	if piece == 1 && delta[0] < 0 || piece == -1 && delta[0] > 0 {
		return false
	}
	return step.direction > 4 || b[(step.row+delta[0]/2)*8+step.column+delta[1]/2]*piece < 0
}

// apply makes a step and reports where the piece landed and whether it was just crowned.
func (b *checkersBoard) apply(step checkersStep) (row, column int8, crowned bool) {
	delta := checkersSteps[step.direction-1]
	row, column = step.row+delta[0], step.column+delta[1]
	piece := b[step.row*8+step.column]
	b[step.row*8+step.column] = 0
	if step.direction <= 4 {
		b[(step.row+delta[0]/2)*8+step.column+delta[1]/2] = 0
	}
	if crowned = piece == 1 && row == 7 || piece == -1 && row == 0; crowned {
		piece *= 2
	}
	b[row*8+column] = piece
	return row, column, crowned
}

// moves lists the side's legal moves; a move is one step or a chain of jumps.
func (b *checkersBoard) moves(side int8) (moves [][]checkersStep) {
	for _, jumps := range []bool{true, false} {
		for square, piece := range b {
			if piece*side <= 0 {
				continue
			}
			row, column := int8(square/8), int8(square%8)
			if jumps {
				moves = b.jumps(row, column, nil, moves)
				continue
			}
			for direction := int8(5); direction <= 8; direction++ {
				if step := (checkersStep{row, column, direction}); b.legal(step) {
					moves = append(moves, []checkersStep{step})
				}
			}
		}
		if len(moves) > 0 {
			break
		}
	}
	return moves
}

func (b checkersBoard) jumps(row, column int8, taken []checkersStep, moves [][]checkersStep) [][]checkersStep {
	ended := true
	for direction := int8(1); direction <= 4; direction++ {
		step := checkersStep{row, column, direction}
		if !b.legal(step) {
			continue
		}
		ended = false
		next, chain := b, append(append([]checkersStep(nil), taken...), step)
		if toRow, toColumn, crowned := next.apply(step); crowned {
			moves = append(moves, chain)
		} else {
			moves = next.jumps(toRow, toColumn, chain, moves)
		}
	}
	if ended && len(taken) > 0 {
		moves = append(moves, taken)
	}
	return moves
}

func (b *checkersBoard) score(side int8) (score int) {
	for square, piece := range b {
		row, worth := square/8, 0
		switch piece {
		case 1:
			worth = 100 + 2*row
		case -1:
			worth = -100 - 2*(7-row)
		case 2, -2:
			worth = int(piece) * 80
		}
		score += worth * int(side)
	}
	return score
}

func (b *checkersBoard) search(side int8, depth, low, high int) int {
	if depth <= 0 {
		return b.score(side)
	}
	moves := b.moves(side)
	if len(moves) == 0 {
		return -checkersWon - depth
	}
	for _, move := range moves {
		next := *b
		for _, step := range move {
			next.apply(step)
		}
		if low = max(low, -next.search(-side, depth-1, -high, -low)); low >= high {
			break
		}
	}
	return low
}

// checkersMove answers the best move of a side as "row column direction" digits, one group per jump.
func checkersMove(board string, depth int, player bool) string {
	b, side := parseCheckersBoard(board), int8(1)
	if player {
		side = -1
	}
	best, bestScore := []checkersStep(nil), -checkersWon*2
	for _, move := range b.moves(side) {
		next := b
		for _, step := range move {
			next.apply(step)
		}
		if score := -next.search(-side, depth, -checkersWon*2, -bestScore); best == nil || score > bestScore {
			best, bestScore = move, score
		}
	}
	groups := make([]string, len(best))
	for index, step := range best {
		groups[index] = strconv.Itoa(int(step.row)) + strconv.Itoa(int(step.column)) + strconv.Itoa(int(step.direction))
	}
	return strings.Join(groups, ",")
}
