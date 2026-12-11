# Remove AIS Windows PATH integration and shims. Retain %USERPROFILE%\.ais credentials until manual cleanup.
$ErrorActionPreference = "Stop"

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

$Marker = Join-Path $Prefix ".ais-install"
if ((Test-IsReparsePoint $Prefix) -or -not (Test-Path -LiteralPath $Marker -PathType Leaf) -or (Test-IsReparsePoint $Marker)) {
    throw "Unrecognized AIS installation; nothing removed."
}
$MarkerValue = (Get-Content -LiteralPath $Marker -Raw).Trim()
if ($MarkerValue -ne "ais-local-install-v1") {
    throw "Unrecognized AIS installation; nothing removed."
}

$BinDir = Join-Path $Prefix "bin"
if (Test-IsReparsePoint $BinDir) {
    throw "Refusing symlink/reparse point bin directory; nothing removed."
}

$TargetAis = Join-Path $BinDir "ais.exe"
if (Test-IsReparsePoint $TargetAis) {
    throw "Foreign symlink found; nothing removed."
}
$TargetDesktop = Join-Path $BinDir "ais-desktop.exe"
if (Test-IsReparsePoint $TargetDesktop) {
    throw "Foreign symlink found; nothing removed."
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
            throw "Foreign $shim found; nothing removed."
        }
    }
}

$UserPath = [Environment]::GetEnvironmentVariable("Path", "User")
if ($UserPath) {
    $NormalizedBin = $BinDir.TrimEnd("\")
    $Filtered = $UserPath -split ";" | Where-Object {
        $_ -and $_.Trim() -ne "" -and -not $_.TrimEnd("\").Equals($NormalizedBin, [System.StringComparison]::OrdinalIgnoreCase)
    }
    [Environment]::SetEnvironmentVariable("Path", ($Filtered -join ";"), "User")
}

foreach ($shim in $Shims) {
    $shimPath = Join-Path $BinDir $shim
    if (Test-Path -LiteralPath $shimPath) {
        Remove-Item -LiteralPath $shimPath -Force
    }
}
if (Test-Path -LiteralPath $TargetAis) {
    Remove-Item -LiteralPath $TargetAis -Force
}
if (Test-Path -LiteralPath $TargetDesktop) {
    Remove-Item -LiteralPath $TargetDesktop -Force
}
$TargetIcon = Join-Path $Prefix "icon.ico"
if ((Test-Path -LiteralPath $TargetIcon) -and -not (Test-IsReparsePoint $TargetIcon)) {
    Remove-Item -LiteralPath $TargetIcon -Force
}
$ProgramsDir = [Environment]::GetFolderPath("Programs")
if ($ProgramsDir) {
    $ShortcutPath = Join-Path $ProgramsDir "AIS.lnk"
    if ((Test-Path -LiteralPath $ShortcutPath) -and -not (Test-IsReparsePoint $ShortcutPath)) {
        Remove-Item -LiteralPath $ShortcutPath -Force
    }
}
if (Test-Path -LiteralPath $Marker) {
    Remove-Item -LiteralPath $Marker -Force
}

if ((Test-Path -LiteralPath $BinDir) -and ((Get-ChildItem -LiteralPath $BinDir -Force | Measure-Object).Count -eq 0)) {
    Remove-Item -LiteralPath $BinDir -Force
}
if ((Test-Path -LiteralPath $Prefix) -and ((Get-ChildItem -LiteralPath $Prefix -Force | Measure-Object).Count -eq 0)) {
    Remove-Item -LiteralPath $Prefix -Force
}

Write-Output "AIS integration removed. Native CLI files were never modified."
Write-Output "Open a new terminal to refresh PATH."
Write-Output "Profile credentials are retained. Close all sessions and follow README offline cleanup to remove them."
