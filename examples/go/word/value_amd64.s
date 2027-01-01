#include "textflag.h"
#include "go_asm.h"

TEXT ·number(SB), NOSPLIT, $0-8
	MOVQ $const_Answer, ret+0(FP)
	RET
