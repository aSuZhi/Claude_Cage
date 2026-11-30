# Compile all installed-shell C# sources with pre-provisioned WebView2 references.
# The production publish project keeps its locked NuGet dependencies.
[CmdletBinding()]
param([Parameter(Mandatory)][string]$WebView2Directory)
$ErrorActionPreference = 'Stop'
$repo = (Resolve-Path (Join-Path $PSScriptRoot '..')).Path
$sources = Join-Path $repo 'desktop/windows'
$count = @(Get-ChildItem -LiteralPath $sources -File -Filter '*.cs').Count
if ($count -ne 16) { throw "Expected the 16 reviewed shell sources, found $count" }
function XmlPath([string]$value) { [Security.SecurityElement]::Escape($value) }
$core = (Resolve-Path -LiteralPath (Join-Path $WebView2Directory 'Microsoft.Web.WebView2.Core.dll')).Path
$forms = (Resolve-Path -LiteralPath (Join-Path $WebView2Directory 'Microsoft.Web.WebView2.WinForms.dll')).Path
$tempRoot = [IO.Path]::GetFullPath([IO.Path]::GetTempPath())
$stage = Join-Path $tempRoot ("cage-shell-offline-" + [Guid]::NewGuid().ToString('N'))
[IO.Directory]::CreateDirectory($stage) | Out-Null
$settings = @{
    DOTNET_CLI_HOME = $stage
    DOTNET_CLI_TELEMETRY_OPTOUT = '1'
    DOTNET_CLI_WORKLOAD_UPDATE_NOTIFY_DISABLE = 'true'
    DOTNET_GENERATE_ASPNET_CERTIFICATE = 'false'
    DOTNET_ADD_GLOBAL_TOOLS_TO_PATH = 'false'
    DOTNET_NOLOGO = 'true'
}
$previous = @{}
try {
    foreach ($name in $settings.Keys) {
        $previous[$name] = [Environment]::GetEnvironmentVariable($name)
        [Environment]::SetEnvironmentVariable($name, $settings[$name])
    }
    $project = Join-Path $stage 'Shell.csproj'
    $nuget = Join-Path $stage 'NuGet.Config'
    [IO.File]::WriteAllText($nuget, '<configuration><packageSources><clear/></packageSources></configuration>')
    Copy-Item -LiteralPath (Join-Path $repo 'global.json') -Destination $stage
    [IO.File]::WriteAllText($project, @"
<Project Sdk="Microsoft.NET.Sdk">
  <PropertyGroup>
    <OutputType>WinExe</OutputType><TargetFramework>net10.0-windows</TargetFramework>
    <UseWindowsForms>true</UseWindowsForms><Nullable>enable</Nullable><ImplicitUsings>enable</ImplicitUsings>
    <TreatWarningsAsErrors>true</TreatWarningsAsErrors><NuGetAudit>false</NuGetAudit>
  </PropertyGroup>
  <ItemGroup>
    <Compile Include="$(XmlPath (Join-Path $sources '*.cs'))"/>
    <Reference Include="Microsoft.Web.WebView2.Core"><HintPath>$(XmlPath $core)</HintPath></Reference>
    <Reference Include="Microsoft.Web.WebView2.WinForms"><HintPath>$(XmlPath $forms)</HintPath></Reference>
  </ItemGroup>
</Project>
"@)
    Push-Location -LiteralPath $stage
    try {
        dotnet build $project --nologo --configfile $nuget -warnaserror
        if ($LASTEXITCODE -ne 0) { throw "Shell compile failed ($LASTEXITCODE)" }
    } finally { Pop-Location }
    Write-Output "Compiled $count shell files with WebView2 $([Reflection.AssemblyName]::GetAssemblyName($core).Version)."
} finally {
    foreach ($name in $previous.Keys) { [Environment]::SetEnvironmentVariable($name, $previous[$name]) }
    $resolved = (Resolve-Path -LiteralPath $stage).Path
    if ($resolved -ne $stage -or [IO.Path]::GetDirectoryName($resolved) -ne $tempRoot.TrimEnd('\','/')) {
        throw "Unexpected compilation directory: $resolved"
    }
    Remove-Item -LiteralPath $resolved -Recurse -Force
}
