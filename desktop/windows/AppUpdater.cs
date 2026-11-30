using System.Reflection;
using System.Text.Json;

namespace Cage.Windows;

internal sealed class AppUpdater : IDisposable
{
    internal const string DisabledMessage = "此构建已关闭宿主应用更新";
    public static string Version => typeof(AppUpdater).Assembly.GetCustomAttribute<AssemblyInformationalVersionAttribute>()?.InformationalVersion ?? "development";
    public static string Root => Path.Combine(Backend.Root, "updates");
    public AppUpdater(Action<Dictionary<string, object?>> changed, Action quit, Action reconnect,
        Func<string>? readPublisher = null, Action<string>? report = null,
        Func<bool>? canUpgradeUnsigned = null, bool standaloneCLI = false) { }

    public bool Installing => false;

    public Dictionary<string, object?> Handle(string operation) => operation switch
    {
        "status" or "check" or "install" or "complete" or "cancel" => CliUpdate.Status("disabled", DisabledMessage),
        _ => throw new InvalidDataException("更新操作无效")
    };

    public async Task<int> RunCLI(Stream input, Stream output, UpdateClients clients, CancellationToken lifetime = default)
    {
        await CliUpdate.Write(output, Handle("status"), lifetime);
        return 1;
    }

    public void MarkReady()
    {
        if (!Guid.TryParse(Environment.GetEnvironmentVariable("CAGE_UPDATE_CONFIRMATION"), out var token)) return;
        Directory.CreateDirectory(Root); UpdatePolicy.PlainPath(Root);
        File.WriteAllText(Path.Combine(Root, "launch-" + token + ".json"), JsonSerializer.Serialize(new { version = Version }));
        Environment.SetEnvironmentVariable("CAGE_UPDATE_CONFIRMATION", null);
    }

    public void Dispose() { }
}

internal sealed record InstallPlan(string Archive, string Digest, string Version, string Publisher,
    string Target, int ParentPid, long ParentStartTicks, string Confirmation, bool UnsignedSource = false, UpdateClients? Clients = null);
