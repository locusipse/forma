#include "board.h"
void board_clear(board *b) { for (int i = 0; i < 9; i++) b->cells[i] = MARK_NONE; }
