# Install the gitlab-activity binary from the GitHub releases (Windows).
#
#   powershell -ExecutionPolicy Bypass -c "irm https://raw.githubusercontent.com/ahmet2mir/gitlab-activity/main/install.ps1 | iex"
#
# Environment:
#   VERSION      release to install, e.g. 0.1.0 (default: latest)
#   INSTALL_DIR  target directory (default: %LOCALAPPDATA%\Programs\gitlab-activity),
#                added to the user PATH when missing
$ErrorActionPreference = 'Stop'
$ProgressPreference = 'SilentlyContinue'

$Repo = 'ahmet2mir/gitlab-activity'
$Name = 'gitlab-activity'
$InstallDir = if ($env:INSTALL_DIR) { $env:INSTALL_DIR } else { Join-Path $env:LOCALAPPDATA "Programs\$Name" }

$Arch = switch ($env:PROCESSOR_ARCHITECTURE) {
    'AMD64' { 'amd64' }
    'ARM64' { 'arm64' }
    default { throw "unsupported architecture: $env:PROCESSOR_ARCHITECTURE" }
}

$Version = $env:VERSION
if (-not $Version) {
    $Version = (Invoke-RestMethod "https://api.github.com/repos/$Repo/releases/latest").tag_name
    if (-not $Version) { throw 'cannot find the latest release' }
}
$Version = $Version.TrimStart('v')

$Archive = "${Name}_${Version}_windows_${Arch}.zip"
$Base = "https://github.com/$Repo/releases/download/v$Version"
$Tmp = Join-Path ([IO.Path]::GetTempPath()) ([Guid]::NewGuid())
New-Item -ItemType Directory -Path $Tmp | Out-Null

try {
    Write-Host "Downloading $Name $Version (windows/$Arch)..."
    Invoke-WebRequest "$Base/$Archive" -OutFile (Join-Path $Tmp $Archive) -UseBasicParsing
    Invoke-WebRequest "$Base/checksums.txt" -OutFile (Join-Path $Tmp 'checksums.txt') -UseBasicParsing

    $Expected = Get-Content (Join-Path $Tmp 'checksums.txt') |
        ForEach-Object { $f = $_ -split '\s+'; if ($f[1] -eq $Archive) { $f[0] } } |
        Select-Object -First 1
    if (-not $Expected) { throw "$Archive not listed in checksums.txt" }
    $Actual = (Get-FileHash (Join-Path $Tmp $Archive) -Algorithm SHA256).Hash
    if ($Actual -ne $Expected) { throw "checksum mismatch for $Archive" }

    Expand-Archive (Join-Path $Tmp $Archive) -DestinationPath $Tmp -Force
    New-Item -ItemType Directory -Path $InstallDir -Force | Out-Null
    Copy-Item (Join-Path $Tmp "$Name.exe") (Join-Path $InstallDir "$Name.exe") -Force
} finally {
    Remove-Item $Tmp -Recurse -Force -ErrorAction SilentlyContinue
}

Write-Host "Installed $(Join-Path $InstallDir "$Name.exe")"
$UserPath = [Environment]::GetEnvironmentVariable('Path', 'User')
if (($UserPath -split ';') -notcontains $InstallDir) {
    $NewPath = (@($UserPath, $InstallDir) | Where-Object { $_ }) -join ';'
    [Environment]::SetEnvironmentVariable('Path', $NewPath, 'User')
    Write-Host "Added $InstallDir to your user PATH; open a new terminal to use $Name."
}
