param([Parameter(Mandatory)][string]$Output)

$ErrorActionPreference = 'Stop'
$notices = [Text.StringBuilder]::new()
[void]$notices.AppendLine('Atlas Windows x64 third-party notices')

function Add-Package([string]$Name, [string]$Directory, [string]$License) {
    [void]$notices.AppendLine()
    [void]$notices.AppendLine("--- $Name ---")
    if ($License) { [void]$notices.AppendLine("License: $License") }
    $files = @(Get-ChildItem -LiteralPath $Directory -File | Where-Object {
        $_.Name -match '^(LICENSE|LICENCE|COPYING|NOTICE)([.\-_].*)?$'
    } | Sort-Object Name)
    if (!$files.Count -and !$License) { throw "No license found for $Name." }
    foreach ($file in $files) {
        [void]$notices.AppendLine($file.Name)
        [void]$notices.AppendLine([IO.File]::ReadAllText($file.FullName))
    }
}

$goRoot = go env GOROOT
if ($LASTEXITCODE -ne 0) { throw 'Cannot find Go standard library license.' }
Add-Package 'Go standard library' $goRoot ''
$modules = @(go list -deps -tags production,wv2runtime.error -f '{{with .Module}}{{if not .Main}}{{.Path}}@{{.Version}}|{{.Dir}}{{end}}{{end}}' .)
if ($LASTEXITCODE -ne 0) { throw 'Cannot enumerate Go modules.' }
foreach ($module in ($modules | Where-Object { $_ } | Sort-Object -Unique)) {
    $name, $directory = $module -split '\|', 2
    Add-Package $name $directory ''
}

Push-Location -LiteralPath 'frontend'
try {
    $dependencies = @(npm.cmd ls --all --omit=dev --parseable)
    if ($LASTEXITCODE -ne 0) { throw 'Cannot enumerate frontend dependencies.' }
    $seen = [Collections.Generic.HashSet[string]]::new([StringComparer]::Ordinal)
    foreach ($directory in $dependencies | Sort-Object) {
        if ($directory -eq (Get-Location).Path) { continue }
        $metadata = Get-Content -Raw -Encoding UTF8 -LiteralPath (Join-Path $directory 'package.json') | ConvertFrom-Json
        $name = "$($metadata.name)@$($metadata.version)"
        if ($seen.Add($name)) { Add-Package $name $directory $metadata.license }
    }
}
finally { Pop-Location }

$nsis = Get-Command makensis.exe -ErrorAction Stop
Add-Package 'NSIS 3.11 (installer runtime)' (Split-Path -Parent $nsis.Source) 'zlib/libpng and bundled component notices'
$rendererDependencies = Get-Content -Raw -Encoding UTF8 (Join-Path $PSScriptRoot 'renderer-dependencies.json') | ConvertFrom-Json
foreach ($kind in 'java', 'plantuml', 'graphviz') {
    $dependency = $rendererDependencies.$kind
    [void]$notices.AppendLine("`n--- $kind@$($dependency.version) ---")
    [void]$notices.AppendLine("License: $($dependency.license)")
    [void]$notices.AppendLine("Binary: $($dependency.url)")
    [void]$notices.AppendLine("SHA-256: $($dependency.sha256)")
    [void]$notices.AppendLine("Corresponding source: renderer-sources/$($dependency.source.Split('/')[-1]) ($($dependency.source))")
    if ($kind -eq 'java') {
        [void]$notices.AppendLine('Module and third-party notices: renderers/java/legal (included in installer)')
        [void]$notices.AppendLine([IO.File]::ReadAllText((Join-Path (Get-Location).Path 'build/bin/renderers/java/legal/java.base/LICENSE')))
    } else {
        [void]$notices.AppendLine([IO.File]::ReadAllText((Join-Path (Get-Location).Path "build/bin/renderers/$kind-LICENSE.txt")))
    }
    if ($kind -eq 'graphviz') {
        [void]$notices.AppendLine([IO.File]::ReadAllText((Join-Path $PSScriptRoot 'graphviz-dependencies-NOTICES.txt')))
    }
}
[IO.File]::WriteAllText($Output, $notices.ToString(), [Text.UTF8Encoding]::new($false))
