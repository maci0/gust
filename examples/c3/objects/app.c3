module app;

extern fn int add(int a, int b);

fn int run() @export("main")
{
    return add(19, 23) == 42 ? 0 : 1;
}
