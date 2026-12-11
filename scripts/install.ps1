# Local-only Windows installer for AIS. Does not download anything or modify native executables.
param(
    [string]$Binary = ""
)

$ErrorActionPreference = "Stop"

$ScriptDir = Split-Path -Parent $MyInvocation.MyCommand.Path
if (-not $Binary) {
    $ArchBinary = if ($env:PROCESSOR_ARCHITECTURE -eq "ARM64") { "ais-windows-arm64.exe" } else { "ais-windows-amd64.exe" }
    $Candidates = @(
        (Join-Path $ScriptDir "ais.exe"),
        (Join-Path $ScriptDir $ArchBinary),
        ".\dist\ais.exe",
        (Join-Path ".\dist" $ArchBinary)
    )
    foreach ($candidate in $Candidates) {
        if (Test-Path -LiteralPath $candidate -PathType Leaf) {
            $Binary = $candidate
            break
        }
    }
}

if (-not $Binary -or -not (Test-Path -LiteralPath $Binary -PathType Leaf)) {
    throw "Build dist\ais.exe first, or pass the path to an ais Windows binary (e.g. .\scripts\install.ps1 .\ais-windows-amd64.exe)."
}

$BinaryPath = (Resolve-Path -LiteralPath $Binary).Path
$VersionOutput = (& $BinaryPath --version 2>$null) -join "`n"
if ($LASTEXITCODE -ne 0 -or -not ($VersionOutput -match '^ais ')) {
    throw "Not an AIS binary: $BinaryPath"
}

$LocalAppData = if ($env:LOCALAPPDATA) { $env:LOCALAPPDATA } else { Join-Path $env:USERPROFILE "AppData\Local" }
$Prefix = if ($env:AIS_INSTALL_DIR) { $env:AIS_INSTALL_DIR } else { Join-Path $LocalAppData "ais" }
if (-not [System.IO.Path]::IsPathRooted($Prefix)) {
    throw "AIS_INSTALL_DIR must be an absolute path: $Prefix"
}

function Test-IsReparsePoint([string]$Path) {
    if (-not (Test-Path -LiteralPath $Path)) {
        return $false
    }
    $item = Get-Item -LiteralPath $Path -Force
    return [bool]($item.Attributes -band [System.IO.FileAttributes]::ReparsePoint)
}

if (Test-Path -LiteralPath $Prefix) {
    if (Test-IsReparsePoint $Prefix) {
        throw "Refusing symlink/reparse point installation directory: $Prefix"
    }
    $Marker = Join-Path $Prefix ".ais-install"
    if (-not (Test-Path -LiteralPath $Marker -PathType Leaf) -or (Test-IsReparsePoint $Marker)) {
        throw "Refusing to overwrite an unrecognized installation directory: $Prefix"
    }
    $MarkerValue = (Get-Content -LiteralPath $Marker -Raw).Trim()
    if ($MarkerValue -ne "ais-local-install-v1") {
        throw "Refusing to overwrite an unrecognized installation directory: $Prefix"
    }
} else {
    New-Item -ItemType Directory -Path $Prefix -Force | Out-Null
    Set-Content -LiteralPath (Join-Path $Prefix ".ais-install") -Value "ais-local-install-v1" -Encoding ASCII
}

$BinDir = Join-Path $Prefix "bin"
if (Test-IsReparsePoint $BinDir) {
    throw "Refusing symlink/reparse point bin directory: $BinDir"
}
if (-not (Test-Path -LiteralPath $BinDir)) {
    New-Item -ItemType Directory -Path $BinDir -Force | Out-Null
}

$TargetAis = Join-Path $BinDir "ais.exe"
if (Test-IsReparsePoint $TargetAis) {
    throw "Refusing symlink/reparse point ais.exe: $TargetAis"
}

$ExistingAisHash = $null
if (Test-Path -LiteralPath $TargetAis -PathType Leaf) {
    $ExistingAisHash = (Get-FileHash -LiteralPath $TargetAis -Algorithm SHA256).Hash
}

$Shims = @("codex.exe", "claude.exe", "agy.exe")
foreach ($shim in $Shims) {
    $shimPath = Join-Path $BinDir $shim
    if (Test-Path -LiteralPath $shimPath) {
        $isManaged = $false
        if ($ExistingAisHash -and (Test-Path -LiteralPath $shimPath -PathType Leaf)) {
            $shimHash = (Get-FileHash -LiteralPath $shimPath -Algorithm SHA256).Hash
            if ($shimHash -eq $ExistingAisHash) {
                $isManaged = $true
            }
        }
        if (-not $isManaged) {
            throw "Refusing to replace foreign $shim at $shimPath"
        }
    }
}

$TempBin = Join-Path $BinDir (".ais-install." + [System.Guid]::NewGuid().ToString("N") + ".exe")
try {
    Copy-Item -LiteralPath $BinaryPath -Destination $TempBin -Force
    Move-Item -LiteralPath $TempBin -Destination $TargetAis -Force
} finally {
    if (Test-Path -LiteralPath $TempBin) {
        Remove-Item -LiteralPath $TempBin -Force -ErrorAction SilentlyContinue
    }
}

foreach ($shim in $Shims) {
    $shimPath = Join-Path $BinDir $shim
    if (Test-Path -LiteralPath $shimPath) {
        Remove-Item -LiteralPath $shimPath -Force
    }
    New-Item -ItemType HardLink -Path $shimPath -Target $TargetAis | Out-Null
}

$UserPath = [Environment]::GetEnvironmentVariable("Path", "User")
$PathEntries = @()
if ($UserPath) {
    $PathEntries = $UserPath -split ";" | Where-Object { $_ -and $_.Trim() -ne "" }
}
$NormalizedBin = $BinDir.TrimEnd("\")
$AlreadyInPath = $false
foreach ($entry in $PathEntries) {
    if ($entry.TrimEnd("\").Equals($NormalizedBin, [System.StringComparison]::OrdinalIgnoreCase)) {
        $AlreadyInPath = $true
        break
    }
}
if (-not $AlreadyInPath) {
    $NewPathEntries = @($BinDir) + $PathEntries
    [Environment]::SetEnvironmentVariable("Path", ($NewPathEntries -join ";"), "User")
}

Write-Output "Installed AIS in $BinDir"
Write-Output "Open a new terminal window and run 'ais doctor' to verify."
Write-Output "Note: Windows support is experimental, and managed agy profiles require macOS."
