# Hare compass example

Four small programs (`north`, `east`, `south`, `west`) share the `compass` module.

Gust does not support `hare` yet. Install [Hare](https://harelang.org) and run its own command from this directory:

```sh
hare build -o north cmd/north
./north
```

`hare run cmd/east` compiles and runs a program in one step.
