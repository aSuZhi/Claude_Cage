using Cage.Windows;

var publisherCalls = 0;
using var updater = new AppUpdater(_ => {}, () => throw new Exception("unexpected installation"), () => {},
    () => { publisherCalls++; return "fixture"; }, canUpgradeUnsigned: () => true);
foreach (var operation in new[] { "status", "check", "install", "complete", "cancel" })
    if (updater.Handle(operation)["phase"] as string != "disabled") return 1;
if (publisherCalls != 0 || await UpdateInstaller.Run() == 0) return 1;
Console.WriteLine("PASS: no signature probe, download or installer handoff");
return 0;
