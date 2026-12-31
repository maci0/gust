ifeq ($(origin CC),default)
CC := cosmocc
endif
CFLAGS ?= -O2 -Wall -Wextra

DIRS := north east south west
BINS := $(addprefix build/,$(DIRS))

.PHONY: all clean

all: $(BINS)

build:
	mkdir -p build

build/compass.o: src/compass.c src/compass.h | build
	$(CC) $(CFLAGS) -Isrc -c -o $@ $<

build/%.o: src/%.c src/compass.h | build
	$(CC) $(CFLAGS) -Isrc -c -o $@ $<

build/%: build/%.o build/compass.o
	$(CC) -o $@ $^

clean:
	rm -rf build
