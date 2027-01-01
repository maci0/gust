{ gust, zig, zigLib, shell ? "/bin/sh", value ? 42 }:
let
  wrap = import ../../nix/zig-builder.nix { inherit gust zig; };
  dependency = builtins.toFile "gust-nix-reference" "declared input";
  common = {
    system = builtins.currentSystem;
    ZIG_LIB_DIR = zigLib;
    ZIG_GLOBAL_CACHE_DIR = ".zig-global";
    ZIG_LOCAL_CACHE_DIR = ".zig-local";
  };
  publish = derivation (common // {
    name = "gust-nix-publish";
    builder = zig;
    args = [ "build-exe" ./publish.zig "-j2" "-OReleaseSmall" "-fstrip"
      "-femit-bin=${builtins.placeholder "out"}" ];
  });
  build = command: environment: derivation (common // environment // {
    name = "gust-nix-object";
    builder = shell;
    inherit publish;
    source = ''
      export const dependency = "${dependency}".*;
      export fn answer() u32 { return ${toString value}; }
    '';
    args = [ "-ec" ''
      printf '%s' "$source" > example.zig
      "$@" -femit-bin=first.o
      "$@" -femit-bin=replay.o
      exec "$publish" "$out"
    '' "compile" ] ++ command ++ [
      "build-obj" "example.zig" "-j2" "-target" "x86_64-linux-musl" "-OReleaseSmall" "-fstrip"
    ];
  });
in {
  inherit publish;
  plain = build [ zig ] { };
  wrapped = build wrap.command (wrap.environment // { GUST_TRACE = "json"; });
}
