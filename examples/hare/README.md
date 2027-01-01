# Hare compass example

## Quick start

Install [Hare](https://harelang.org) and Gust. From this directory, build and run one program.

```sh
gust --trace hare build -j2 -o north cmd/north
./north
```

The four programs (`north`, `east`, `south`, `west`) share the `compass` module. [Build one executable across workers](../../docs/guides/hare.md) to see which modules each machine compiles.

Plain `hare build -o north cmd/north` builds the same command. `hare run cmd/east` compiles and runs a program in one step.
