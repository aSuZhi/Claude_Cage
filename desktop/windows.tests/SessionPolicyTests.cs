using Cage.Windows;

internal static class SessionPolicyTests
{
    internal static void Run()
    {
        const int port = 4321;
        if (UpdatePolicy.Entry("http://localhost:4321/").Port != port ||
            !UpdatePolicy.IsWorkbenchResource("http://localhost:4321/api/status", port) ||
            !UpdatePolicy.IsWorkbenchResource("ws://localhost:4321/api/terminal", port))
            throw new Exception("Local origin refused");

        foreach (string resource in new[] { "http://localhost:4322/image", "ws://localhost:4322/stream",
                "https://localhost:4321/image", "http://u@localhost:4321/", "http://localhost.invalid:4321/", "file:///tmp/x" })
            if (UpdatePolicy.IsWorkbenchResource(resource, port))
                throw new Exception("Unexpected resource origin");
        foreach (string raw in new[] { "http://localhost:4321/#ticket", "http://localhost:4321/?token=fixture", "http://localhost:4321/api/" })
        {
            try { UpdatePolicy.Entry(raw); }
            catch (InvalidDataException) { continue; }
            throw new Exception("URL carried a private launch capability");
        }
        Console.WriteLine("PASS native entry, HTTP/WebSocket origin and resource policy");
    }
}
