#ifndef BOARD_H
#define BOARD_H
#include "../terms/terms.h"
typedef struct { mark cells[9]; } board;
void board_clear(board *b);
#endif
