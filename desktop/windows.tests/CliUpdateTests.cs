using System.Reflection;
using System.Text;
using System.Text.Json;
using Cage.Windows;

internal static class CliUpdateTests
{
    // The test controls only stdin. The same updater and wire writer service both the GUI and a cold CLI.
    private sealed class PendingConfirmation : MemoryStream
    {
        public TaskCompletionSource Waiting { get; } = new(TaskCreationOptions.RunContinuationsAsynchronously);
        public TaskCompletionSource CloseInput { get; } = new(TaskCreationOptions.RunContinuationsAsynchronously);
        public override async ValueTask<int> ReadAsync(Memory<byte> buffer, CancellationToken token = default)
        {
            Waiting.TrySetResult();
            await CloseInput.Task.WaitAsync(token);
            return 0;
        }
    }

    private static JsonElement[] Frames(MemoryStream output) => Encoding.UTF8.GetString(output.ToArray())
        .Split('\n', StringSplitOptions.RemoveEmptyEntries).Select(line => JsonSerializer.Deserialize<JsonElement>(line)).ToArray();

    public static async Task Run()
    {
        void Check(bool condition, string message) { if (!condition) throw new Exception(message); }
        using var deadline = new CancellationTokenSource(TimeSpan.FromSeconds(15));
        foreach (var text in new[] { "", "INSTALL", "install\n", "INSTALL\r\n", "INSTALL \n", "OK\n", "INSTALL\n" })
        {
            using var input = new MemoryStream(Encoding.UTF8.GetBytes(text));
            Check(await CliUpdate.ReadInstall(input, deadline.Token) == (text == "INSTALL\n"), "confirmation framing changed");
        }
        var process = UpdateProcess.Identify(Environment.ProcessId, Environment.ProcessPath!);
        using (var pinned = process.Pin(Environment.ProcessPath!)) Check(pinned.Id == Environment.ProcessId, "wrong participant");
        try { using var wrong = (process with { StartTicks = process.StartTicks + 1 }).Pin(Environment.ProcessPath!); throw new Exception("stale PID accepted"); }
        catch (IOException) { }
        try { using var wrong = process.Pin(Path.Combine(Path.GetTempPath(), "different.exe")); throw new Exception("wrong installed executable accepted"); }
        catch (IOException) { }

        using var updater = new AppUpdater(_ => {}, () => throw new Exception("unexpected quit"), () => {}, standaloneCLI: true);
        using var response = new MemoryStream();
        if (await updater.RunCLI(Stream.Null, response, new(null), deadline.Token) != 1 ||
            Frames(response).Single().Text("phase") != "disabled") throw new Exception("CLI update was not disabled");
        using var progress = new MemoryStream();
        await CliUpdate.Write(progress, new() { ["phase"] = "downloading", ["receivedBytes"] = 3L, ["totalBytes"] = 9L, ["archivePath"] = "private", ["sha256"] = "private" });
        var frame = Frames(progress).Single();
        Check(frame.GetProperty("receivedBytes").GetInt64() == 3 && frame.GetProperty("totalBytes").GetInt64() == 9 &&
            !frame.TryGetProperty("archivePath", out _) && !frame.TryGetProperty("sha256", out _), "progress protocol leaked an internal update field");
        if (OperatingSystem.IsWindows())
        {
            var key = "test-" + Guid.NewGuid().ToString("N");
            using var done = CancellationTokenSource.CreateLinkedTokenSource(deadline.Token);
            var broker = CliUpdatePipe.Serve(key, async (stream, clients, token) => {
                Check(clients.Relay?.Pid == Environment.ProcessId && clients.Terminal == null, "pipe lost the native relay identity");
                await CliUpdate.Write(stream, CliUpdate.Status("ready", "fixture"), token);
                Check(!await CliUpdate.ReadInstall(stream, token), "relay converted EOF into consent");
                await CliUpdate.Write(stream, CliUpdate.Status("canceled", "fixture"), token);
                return 0;
            }, done.Token);
            using var relayOutput = new MemoryStream();
            try
            {
                Check(await CliUpdatePipe.Connect(key, null, Stream.Null, relayOutput) == 0 &&
                    Frames(relayOutput).Select(s => s.Text("phase")).SequenceEqual(["ready", "canceled"]), "desktop pipe relay failed");
            }
            finally { done.Cancel(); await broker; }
        }
        Console.WriteLine("Windows CLI update protocol: confirmation framing, EOF, participant identity, concurrent UI and CLI ownership, and bounded progress fields passed.");
    }
}
