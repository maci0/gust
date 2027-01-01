C3C ?= c3c
SUM_C3C ?= $(C3C)
APP_C3C ?= $(C3C)
C3FLAGS := --use-stdlib=no --single-module=yes -g0 --threads 1 --x86cpu=baseline --linux-libc=gnu

calc: app.o sum.o
	$(CC) $(LDFLAGS) $^ -o $@

app.o: app.c3
	$(APP_C3C) compile-only $< $(C3FLAGS) -o $@

sum.o: sum.c3
	$(SUM_C3C) compile-only $< $(C3FLAGS) -o $@
