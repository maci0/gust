using System.Runtime.InteropServices;

public static class Answer
{
    [DllImport("answer", EntryPoint = "answer")]
    public static extern int Value();
}
