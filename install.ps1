# One-command installer for AIS CLI on Windows (PowerShell).
# Verifies SHA256 checksums against GitHub Release sums before installing.
$ErrorActionPreference = "Stop"
try { [Net.ServicePointManager]::SecurityProtocol = [Net.ServicePointManager]::SecurityProtocol -bor [Net.SecurityProtocolType]::Tls12 } catch {}

$Repo = "newlife211199/ais"
$Arch = if ($env:PROCESSOR_ARCHITECTURE -eq "ARM64") { "arm64" } else { "amd64" }

function Resolve-Version {
    if ($env:AIS_VERSION) {
        return $env:AIS_VERSION.TrimStart("v")
    }
    try {
        $atom = (Invoke-WebRequest -Uri "https://github.com/$Repo/releases.atom" -UseBasicParsing).Content
        if ($atom -match '<entry>[\s\S]*?/releases/tag/(v[^"/?#<]+)') {
            return $Matches[1].TrimStart("v")
        }
    } catch {}
    try {
        $releases = Invoke-RestMethod -Uri "https://api.github.com/repos/$Repo/releases?per_page=20" -Headers @{ "User-Agent" = "ais-installer" }
        $latest = $releases | Where-Object { -not $_.draft } | Sort-Object { [DateTime]::Parse($_.published_at) } -Descending | Select-Object -First 1
        if ($latest -and $latest.tag_name) {
            return $latest.tag_name.TrimStart("v")
        }
    } catch {}
    throw "Could not determine latest release version (set `$env:AIS_VERSION = '0.1.0-rc10' and retry)."
}

function Assert-Checksum([string]$FilePath, [string]$AssetName, [string]$SumsPath) {
    $expected = $null
    foreach ($line in Get-Content -LiteralPath $SumsPath) {
        if ($line -match '^([0-9a-fA-F]{64})\s+\*?(.+)$') {
            if ($Matches[2].Trim() -eq $AssetName) {
                $expected = $Matches[1].ToLowerInvariant()
                break
            }
        }
    }
    if (-not $expected) {
        throw "Checksum entry for $AssetName not found in $SumsPath"
    }
    $actual = (Get-FileHash -LiteralPath $FilePath -Algorithm SHA256).Hash.ToLowerInvariant()
    if ($expected -ne $actual) {
        throw "SHA256 mismatch for $AssetName (expected $expected, got $actual)"
    }
}

$Version = Resolve-Version
$BaseUrl = "https://github.com/$Repo/releases/download/v$Version"
$RawUrl = "https://raw.githubusercontent.com/$Repo/v$Version"

$TempDir = Join-Path ([System.IO.Path]::GetTempPath()) ("ais-install-" + [System.Guid]::NewGuid().ToString("N"))
New-Item -ItemType Directory -Path $TempDir -Force | Out-Null

Write-Output "Installing AIS v$Version (windows/$Arch)..."

try {
    $ZipName = "ais-windows-$Version.zip"
    $PkgSums = Join-Path $TempDir "PACKAGE_SHA256SUMS"
    $ZipPath = Join-Path $TempDir $ZipName
    $UsedZip = $false

    try {
        Invoke-WebRequest -Uri "$BaseUrl/PACKAGE_SHA256SUMS" -OutFile $PkgSums -UseBasicParsing
        $hasZipEntry = (Get-Content -LiteralPath $PkgSums) | Where-Object { $_ -match [regex]::Escape($ZipName) }
        if ($hasZipEntry) {
            Invoke-WebRequest -Uri "$BaseUrl/$ZipName" -OutFile $ZipPath -UseBasicParsing
            Assert-Checksum $ZipPath $ZipName $PkgSums
            Expand-Archive -LiteralPath $ZipPath -DestinationPath $TempDir -Force
            & (Join-Path $TempDir "ais-windows-$Version\install.ps1")
            $UsedZip = $true
        }
    } catch {}

    if (-not $UsedZip) {
        $ExeName = "ais-windows-$Arch.exe"
        $SumsPath = Join-Path $TempDir "SHA256SUMS"
        $ExePath = Join-Path $TempDir $ExeName
        $ScriptPath = Join-Path $TempDir "install.ps1"

        Invoke-WebRequest -Uri "$BaseUrl/SHA256SUMS" -OutFile $SumsPath -UseBasicParsing
        Invoke-WebRequest -Uri "$BaseUrl/$ExeName" -OutFile $ExePath -UseBasicParsing
        Assert-Checksum $ExePath $ExeName $SumsPath

        try {
            Invoke-WebRequest -Uri "$RawUrl/scripts/install.ps1" -OutFile $ScriptPath -UseBasicParsing
        } catch {
            Invoke-WebRequest -Uri "https://raw.githubusercontent.com/$Repo/main/scripts/install.ps1" -OutFile $ScriptPath -UseBasicParsing
        }
        & $ScriptPath -Binary $ExePath
    }

    $LocalAppData = if ($env:LOCALAPPDATA) { $env:LOCALAPPDATA } else { Join-Path $env:USERPROFILE "AppData\Local" }
    $Prefix = if ($env:AIS_INSTALL_DIR) { $env:AIS_INSTALL_DIR } else { Join-Path $LocalAppData "ais" }
    $BinDir = Join-Path $Prefix "bin"

    if ($env:AIS_NO_DESKTOP -ne "1") {
        $DesktopZipName = "ais-desktop-windows-$Arch-$Version.zip"
        $DesktopSums = Join-Path $TempDir "DESKTOP_SHA256SUMS"
        $DesktopZipPath = Join-Path $TempDir $DesktopZipName
        $DesktopInstalled = $false

        try {
            Invoke-WebRequest -Uri "$BaseUrl/DESKTOP_SHA256SUMS" -OutFile $DesktopSums -UseBasicParsing
            $hasDesktopEntry = (Get-Content -LiteralPath $DesktopSums) | Where-Object { $_ -match [regex]::Escape($DesktopZipName) }
            if ($hasDesktopEntry) {
                Invoke-WebRequest -Uri "$BaseUrl/$DesktopZipName" -OutFile $DesktopZipPath -UseBasicParsing
                Assert-Checksum $DesktopZipPath $DesktopZipName $DesktopSums
                Expand-Archive -LiteralPath $DesktopZipPath -DestinationPath $TempDir -Force

                $DesktopExtractDir = Join-Path $TempDir "ais-desktop-windows-$Arch-$Version"
                $DesktopSrcExe = Join-Path $DesktopExtractDir "ais-desktop.exe"
                if (Test-Path -LiteralPath $DesktopSrcExe -PathType Leaf) {
                    $TargetDesktop = Join-Path $BinDir "ais-desktop.exe"
                    $TempDesktop = Join-Path $BinDir (".ais-desktop-install." + [System.Guid]::NewGuid().ToString("N") + ".exe")
                    Copy-Item -LiteralPath $DesktopSrcExe -Destination $TempDesktop -Force
                    Move-Item -LiteralPath $TempDesktop -Destination $TargetDesktop -Force

                    $IconSrc = Join-Path $DesktopExtractDir "icon.ico"
                    $TargetIcon = Join-Path $Prefix "icon.ico"
                    if (Test-Path -LiteralPath $IconSrc -PathType Leaf) {
                        Copy-Item -LiteralPath $IconSrc -Destination $TargetIcon -Force
                    }

                    try {
                        $ProgramsDir = [Environment]::GetFolderPath("Programs")
                        if ($ProgramsDir) {
                            $ShortcutPath = Join-Path $ProgramsDir "AIS.lnk"
                            $WshShell = New-Object -ComObject WScript.Shell
                            $Shortcut = $WshShell.CreateShortcut($ShortcutPath)
                            $Shortcut.TargetPath = $TargetDesktop
                            $Shortcut.WorkingDirectory = $BinDir
                            $Shortcut.Description = "AIS Desktop"
                            if (Test-Path -LiteralPath $TargetIcon -PathType Leaf) {
                                $Shortcut.IconLocation = "$TargetIcon,0"
                            }
                            $Shortcut.Save()
                        }
                    } catch {}

                    Write-Output "Installed AIS Desktop in $TargetDesktop (and Start Menu shortcut 'AIS')."
                    $DesktopInstalled = $true
                }
            }
        } catch {}

        if (-not $DesktopInstalled) {
            Write-Output "No prebuilt AIS Desktop archive for windows/$Arch in v$Version; CLI installed."
        }
    }

    if (($env:Path -split ";") -notcontains $BinDir) {
        $env:Path = "$BinDir;$env:Path"
    }
} finally {
    if (Test-Path -LiteralPath $TempDir) {
        Remove-Item -LiteralPath $TempDir -Recurse -Force -ErrorAction SilentlyContinue
    }
}
