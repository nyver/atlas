param([string]$NsisDirectory)

$ErrorActionPreference = 'Stop'
$root = Split-Path -Parent $PSScriptRoot
Push-Location -LiteralPath $root
$oldPath = $env:PATH
try {
    if ($NsisDirectory) {
        $env:PATH = (Resolve-Path -LiteralPath $NsisDirectory).Path + ';' + $env:PATH
    }
    if ((go version) -notmatch 'go1\.26\.6 windows/amd64$' -or
        (node --version) -ne 'v24.15.0' -or
        (wails version | Out-String) -notmatch '(?<![\d.])v?2\.15\.0(?![\d.])' -or
        (makensis /VERSION) -ne 'v3.11') {
        throw 'Use Go 1.26.6 (windows/amd64), Node 24.15.0, Wails 2.15.0 and NSIS 3.11.'
    }

    go mod verify
    if ($LASTEXITCODE -ne 0) { throw 'Go module verification failed.' }
    npm.cmd --prefix frontend ci
    if ($LASTEXITCODE -ne 0) { throw 'Frontend dependency installation failed.' }
    $output = New-Item -ItemType Directory -Force -Path 'build/bin'
    & (Join-Path $PSScriptRoot 'prepare-renderers.ps1') -IncludeSources
    & (Join-Path $PSScriptRoot 'windows-notices.ps1') -Output (Join-Path $output.FullName 'THIRD-PARTY-NOTICES.txt')

    $started = [DateTime]::UtcNow
    wails build -nsis -platform windows/amd64 -installscope user -webview2 error
    if ($LASTEXITCODE -ne 0) { throw 'Windows packaging failed.' }
    $installer = Get-Item -LiteralPath (Join-Path $output.FullName 'Atlas-amd64-installer.exe')
    if ($installer.LastWriteTimeUtc -lt $started) { throw 'Installer is stale.' }
    $metadata = Get-Content -Raw -Encoding UTF8 -LiteralPath 'wails.json' | ConvertFrom-Json
    if ($installer.VersionInfo.ProductVersion -ne $metadata.info.productVersion) { throw 'Wrong installer version.' }
    $executable = Join-Path $output.FullName 'Atlas.exe'
    $stream = [IO.File]::OpenRead($executable)
    $reader = [IO.BinaryReader]::new($stream)
    try {
        $stream.Position = 0x3c
        $stream.Position = $reader.ReadInt32()
        if ($reader.ReadUInt32() -ne 0x4550 -or $reader.ReadUInt16() -ne 0x8664) {
            throw 'The packaged Atlas binary is not Windows AMD64.'
        }
    } finally { $reader.Dispose() }

    $hash = (Get-FileHash -LiteralPath $installer.FullName -Algorithm SHA256).Hash
    $checksums = @("$hash  $($installer.Name)")
    Get-ChildItem -LiteralPath (Join-Path $output.FullName 'renderer-sources') -File | Sort-Object Name | ForEach-Object {
        $checksums += "$((Get-FileHash -LiteralPath $_.FullName).Hash)  renderer-sources/$($_.Name)"
    }
    [IO.File]::WriteAllText((Join-Path $output.FullName 'SHA256SUMS.txt'), ($checksums -join "`n") + "`n", [Text.UTF8Encoding]::new($false))
    Write-Output "$($installer.FullName) ($hash)"
} finally {
    $env:PATH = $oldPath
    Pop-Location
}
