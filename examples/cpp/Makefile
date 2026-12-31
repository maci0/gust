CXX ?= c++
CXXFLAGS ?= -std=c++17 -O2 -Wall -Wextra -Werror
BUILD ?= build
DIRECTIONS := north east south west
EXECUTABLES := $(addprefix $(BUILD)/,$(DIRECTIONS))

.PHONY: all test clean

all: $(EXECUTABLES)

$(BUILD):
	mkdir -p $(BUILD)

$(BUILD)/%.o: src/%.cpp src/compass.hpp | $(BUILD)
	$(CXX) $(CXXFLAGS) -c $< -o $@

$(EXECUTABLES): $(BUILD)/%: $(BUILD)/%.o $(BUILD)/compass.o
	$(CXX) $(LDFLAGS) $^ -o $@

test: all
	@for dir in $(DIRECTIONS); do \
		out=$$($(BUILD)/$$dir); \
		if [ "$$out" != "$$dir" ]; then \
			printf 'expected %s, got %s\n' "$$dir" "$$out" >&2; \
			exit 1; \
		fi; \
	done
	@echo "4/4 tests passed"

clean:
	rm -rf $(BUILD)
