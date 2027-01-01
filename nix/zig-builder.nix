{ gust, zig }:
{
  command = [ gust "--local" "zig" ];
  environment = {
    GUST_ZIG = zig;
    GUST_CACHE_DIR = ".gust";
  };
}
