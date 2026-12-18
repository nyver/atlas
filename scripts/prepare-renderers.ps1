param([switch]$UpdateManifest, [switch]$IncludeSources, [string]$ArchiveDirectory)

$ErrorActionPreference = 'Stop'
Add-Type -AssemblyName System.IO.Compression.FileSystem
$root = Split-Path -Parent $PSScriptRoot
$output = (New-Item -ItemType Directory -Force -Path (Join-Path $root 'build/bin')).FullName
if (!$ArchiveDirectory) { $ArchiveDirectory = Join-Path $output 'renderer-downloads' }
$downloads = (New-Item -ItemType Directory -Force -Path $ArchiveDirectory).FullName
$dependencies = Get-Content -Raw -Encoding UTF8 (Join-Path $PSScriptRoot 'renderer-dependencies.json') | ConvertFrom-Json
$manifestPath = Join-Path $root 'internal/render/bundle_files.json'

function Get-VerifiedFile($Name, $Url, $Hash) {
    $file = Join-Path $downloads $Name
    if (!(Test-Path -LiteralPath $file)) {
        $temporary = "$file.download"
        curl.exe --fail --location --silent --show-error --retry 2 -o $temporary $Url
        if ($LASTEXITCODE -ne 0) { throw "Download failed: $Name" }
        if ((Get-FileHash -LiteralPath $temporary).Hash -ne $Hash) { throw "Invalid download: $Name" }
        Move-Item -LiteralPath $temporary -Destination $file
    }
    if ((Get-FileHash -LiteralPath $file).Hash -ne $Hash) { throw "Invalid archive: $Name" }
    return $file
}

function Expand-VerifiedZip($Archive, $Prefix, $Destination) {
    $zip = [IO.Compression.ZipFile]::OpenRead($Archive)
    try {
        foreach ($entry in $zip.Entries) {
            if (!$entry.FullName.StartsWith("$Prefix/", [StringComparison]::Ordinal)) { throw 'Unexpected archive layout.' }
            $relative = $entry.FullName.Substring($Prefix.Length + 1)
            if (!$relative -or $relative.EndsWith('/')) { continue }
            $target = [IO.Path]::GetFullPath((Join-Path $Destination $relative))
            if (!$target.StartsWith($Destination + '\', [StringComparison]::OrdinalIgnoreCase) -or $relative.Contains(':')) { throw 'Invalid archive path.' }
            [void][IO.Directory]::CreateDirectory([IO.Path]::GetDirectoryName($target))
            [IO.Compression.ZipFileExtensions]::ExtractToFile($entry, $target, $false)
        }
    } finally { $zip.Dispose() }
}

$stage = (New-Item -ItemType Directory -Path (Join-Path $output ('renderer-stage-' + [Guid]::NewGuid().ToString('N')))).FullName
try {
    foreach ($kind in @('java', 'plantuml', 'graphviz')) {
        $dependency = $dependencies.$kind
        $archive = Get-VerifiedFile $dependency.file $dependency.url $dependency.sha256
        if ($kind -eq 'plantuml') {
            Copy-Item -LiteralPath $archive -Destination (Join-Path $stage 'plantuml.jar')
        } else {
            $destination = (New-Item -ItemType Directory -Path (Join-Path $stage $kind)).FullName
            Expand-VerifiedZip $archive $dependency.folder $destination
        }
        if ($dependency.licenseUrl) {
            $license = Get-VerifiedFile ($kind.Substring(0,1).ToUpper() + $kind.Substring(1) + '-LICENSE.txt') $dependency.licenseUrl $dependency.licenseSha256
            Copy-Item -LiteralPath $license -Destination (Join-Path $stage "$kind-LICENSE.txt")
        }
        if ($IncludeSources) {
            $source = Get-VerifiedFile ($dependency.source.Split('/')[-1]) $dependency.source $dependency.sourceSha256
            $sources = (New-Item -ItemType Directory -Force -Path (Join-Path $output 'renderer-sources')).FullName
            Copy-Item -LiteralPath $source -Destination $sources -Force
            foreach ($extra in $dependency.extraSources) {
                $source = Get-VerifiedFile ($extra.url.Split('/')[-1]) $extra.url $extra.sha256
                Copy-Item -LiteralPath $source -Destination $sources -Force
            }
        }
    }

    foreach ($required in @('java/bin/java.exe', 'java/lib/modules', 'java/legal/java.base/LICENSE', 'plantuml.jar', 'graphviz/bin/dot.exe', 'graphviz/bin/config8', 'graphviz-LICENSE.txt', 'plantuml-LICENSE.txt')) {
        if (!(Test-Path -LiteralPath (Join-Path $stage $required) -PathType Leaf)) { throw "Missing component: $required" }
    }
    $files = [ordered]@{}
    Get-ChildItem -LiteralPath $stage -Recurse -File | Sort-Object FullName | ForEach-Object {
        $relative = $_.FullName.Substring($stage.Length + 1).Replace('\', '/')
        $files[$relative] = (Get-FileHash -LiteralPath $_.FullName).Hash.ToLowerInvariant()
    }
    $manifest = [ordered]@{ java = $dependencies.java.version; plantuml = $dependencies.plantuml.version; graphviz = $dependencies.graphviz.version; files = $files }
    if ($UpdateManifest) {
        [IO.File]::WriteAllText($manifestPath, (($manifest | ConvertTo-Json -Depth 4) + "`n"), [Text.UTF8Encoding]::new($false))
    } else {
        $expected = Get-Content -Raw -Encoding UTF8 $manifestPath | ConvertFrom-Json
        if ($expected.java -ne $manifest.java -or $expected.plantuml -ne $manifest.plantuml -or $expected.graphviz -ne $manifest.graphviz -or
            @($expected.files.PSObject.Properties).Count -ne $files.Count) { throw 'Renderer manifest mismatch.' }
        foreach ($file in $expected.files.PSObject.Properties) {
            if ($files[$file.Name] -ne $file.Value) { throw "Renderer manifest mismatch: $($file.Name)" }
        }
    }
    $target = Join-Path $output 'renderers'
    if (Test-Path -LiteralPath $target) {
        $existing = Get-Item -LiteralPath $target
        if ($existing.FullName -ne $target -or ($existing.Attributes -band [IO.FileAttributes]::ReparsePoint)) { throw 'Invalid renderer directory.' }
        Remove-Item -LiteralPath $target -Recurse -Force
    }
    Move-Item -LiteralPath $stage -Destination $target
    # Generate an exact list of package-owned paths for NSIS. Refuse reparse
    # points before touching the files so uninstall cannot follow a junction.
    $directories = @('') + @(Get-ChildItem -LiteralPath $target -Directory -Recurse | ForEach-Object { $_.FullName.Substring($target.Length) } | Sort-Object)
    $cleanup = [Text.StringBuilder]::new()
    [void]$cleanup.AppendLine('!macro AtlasCheckRendererTree')
    $paths = @($directories | ForEach-Object { 'renderers' + $_ }) + @($files.Keys | ForEach-Object { 'renderers\' + $_.Replace('/', '\') })
    foreach ($relative in $paths) {
        [void]$cleanup.AppendLine(('  System::Call ''kernel32::GetFileAttributesW(w "$INSTDIR\{0}") i.r9''' -f $relative))
        [void]$cleanup.AppendLine('  IntCmp $9 -1 +4')
        [void]$cleanup.AppendLine('  IntOp $9 $9 & 0x400')
        [void]$cleanup.AppendLine('  StrCmp $9 0 +2')
        [void]$cleanup.AppendLine('  Abort "Invalid renderer directory"')
    }
    [void]$cleanup.AppendLine('!macroend')
    [void]$cleanup.AppendLine('!macro AtlasDeleteRenderers')
    foreach ($relative in $files.Keys) {
        [void]$cleanup.AppendLine(('  Delete "$INSTDIR\renderers\{0}"' -f $relative.Replace('/', '\')))
    }
    foreach ($directory in ($directories | Sort-Object -Descending)) {
        [void]$cleanup.AppendLine(('  RMDir "$INSTDIR\renderers{0}"' -f $directory))
    }
    [void]$cleanup.AppendLine('!macroend')
    [IO.File]::WriteAllText((Join-Path $output 'renderer-cleanup.nsh'), $cleanup.ToString(), [Text.UTF8Encoding]::new($false))
    Write-Output "Verified renderer bundle: $target"
} finally {
    if (Test-Path -LiteralPath $stage) {
        $resolved = Get-Item -LiteralPath $stage
        if ($resolved.FullName -eq $stage -and $stage.StartsWith($output + '\renderer-stage-', [StringComparison]::OrdinalIgnoreCase)) {
            Remove-Item -LiteralPath $stage -Recurse -Force
        }
    }
}
