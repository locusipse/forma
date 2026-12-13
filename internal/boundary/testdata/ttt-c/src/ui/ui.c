#include <stdio.h>
#include "../rules/rules.h"
#include "../board/board.h" // VIOLATION undeclared-import
int main(void) { board b; board_clear(&b); return rules_place(&b, 0); }
