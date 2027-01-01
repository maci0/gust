# C3 compass example

## Quick start

From this directory, use the installed C3 compiler through Gust to build and run one direction.

```sh
gust c3c build north
gust c3c run north
```

Four independent executables (`north`, `east`, `south`, `west`) share the `compass` module. This project uses the standard library, so Gust passes the commands through to the local compiler. Plain `c3c build north` and `c3c run north` work too.

For a program with two independently compiled objects, follow [the C3 worker guide](../../docs/guides/c3.md) using the [objects example](objects).
