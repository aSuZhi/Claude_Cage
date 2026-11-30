using System.Collections.Concurrent;
using System.Reflection;
using System.Security.Cryptography;
using System.Text.Json;
using Cage.Windows;

internal static class AppUpdaterTests
{
    public static bool BackendFixture(string operation)
    {
        var phase = Environment.GetEnvironmentVariable("CAGE_UPDATER_TEST_PHASE");
        if (phase == null) return false;
        File.AppendAllText(Path.Combine(Backend.Root, "update-requests"), operation + "\n");
        if (phase == "early-current") { Console.WriteLine("""{"phase":"current"}"""); Environment.Exit(1); }
        if (phase == "invalid-handoff")
        {
            // Keep the file open after the invalid result until the updater stops this process.
            using var held = File.Open(Path.Combine(Backend.Root, "downloader.lock"), FileMode.Create, FileAccess.Write, FileShare.None);
            Console.WriteLine("""{"phase":"handed_off"}""");
            Thread.Sleep(TimeSpan.FromSeconds(10));
            return true;
        }
        Console.WriteLine(JsonSerializer.Serialize(new {
            phase = operation == "download" && phase != "current" ? "failed" : phase,
            latestVersion = "99.0.0", message = "fixture response",
            retryAt = phase == "failed" ? DateTimeOffset.UtcNow.AddHours(1).ToString("O") : "",
        }));
        if (phase == "failed") Environment.Exit(1);
        return true;
    }

    public static Task Run()
    {
        var calls = 0;
        using var updater = new AppUpdater(_ => calls++, () => calls++, () => calls++,
            () => { calls++; return "fixture"; }, canUpgradeUnsigned: () => { calls++; return true; });
        foreach (var operation in new[] { "status", "check", "install", "complete", "cancel" })
            if (updater.Handle(operation)["phase"] as string != "disabled") throw new Exception(operation);
        if (calls != 0 || updater.Installing) throw new Exception("Disabled updater consulted a publisher or started a transaction");
        return Task.CompletedTask;
    }
}
