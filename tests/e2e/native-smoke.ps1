param(
    [string]$AtlasExe = 'build/bin/Atlas.exe', [switch]$SearchOnly, [switch]$VisualOnly, [switch]$GitOnly, [switch]$AssistantOnly, [switch]$ForgetOnly, [switch]$DiagnosticsOnly, [switch]$LivePreviewOnly, [switch]$MermaidOnly, [switch]$EditorToolsOnly, [switch]$AssistantCopyOnly, [switch]$FileOperationsOnly, [switch]$RecoveryOnly, [switch]$QuickCaptureOnly,
    [int]$Width = 0, [int]$Height = 0,
    [string]$Java, [string]$PlantUML, [string]$PlantUMLVersion,
    [string]$PreviousInstaller, [string]$UpgradeInstaller, [string]$CleanInstaller, [switch]$RequireCleanEnvironment, [switch]$RepairOnly
)

$ErrorActionPreference = 'Stop'
Add-Type -AssemblyName UIAutomationClient
Add-Type -AssemblyName UIAutomationTypes
Add-Type -AssemblyName System.Windows.Forms

if (-not ('AtlasSmokeWindow' -as [type])) {
Add-Type @'
using System;
using System.Runtime.InteropServices;
using System.Text;
public static class AtlasSmokeWindow {
    private delegate bool Visitor(IntPtr hwnd, IntPtr param);
    [DllImport("user32.dll")] private static extern bool EnumWindows(Visitor visitor, IntPtr param);
    [DllImport("user32.dll")] private static extern bool EnumChildWindows(IntPtr hwnd, Visitor visitor, IntPtr param);
    [DllImport("user32.dll")] private static extern uint GetWindowThreadProcessId(IntPtr hwnd, out uint pid);
    [DllImport("user32.dll", CharSet=CharSet.Unicode)] private static extern int GetClassName(IntPtr hwnd, StringBuilder name, int capacity);
    [DllImport("user32.dll", CharSet=CharSet.Unicode)] private static extern int GetWindowText(IntPtr hwnd, StringBuilder title, int capacity);
    [DllImport("user32.dll")] private static extern bool IsWindowVisible(IntPtr hwnd);
    [DllImport("user32.dll")] private static extern int GetDlgCtrlID(IntPtr hwnd);
    [DllImport("user32.dll")] public static extern bool PostMessage(IntPtr hwnd,uint msg,IntPtr wp,IntPtr lp);
    [DllImport("user32.dll")] public static extern bool SetForegroundWindow(IntPtr hwnd);
    [DllImport("user32.dll")] public static extern IntPtr GetForegroundWindow();
    [DllImport("user32.dll")] public static extern uint GetDpiForWindow(IntPtr hwnd);
    [DllImport("user32.dll")] private static extern bool SetWindowPos(IntPtr hwnd, IntPtr after, int x, int y, int width, int height, uint flags);
    [DllImport("user32.dll", CharSet=CharSet.Unicode)] private static extern IntPtr SendMessageTimeout(IntPtr hwnd, uint message, IntPtr wp, string text, uint flags, uint timeout, out IntPtr result);
    [DllImport("user32.dll")] private static extern bool AttachThreadInput(uint first, uint second, bool attach);
    [DllImport("user32.dll")] private static extern void keybd_event(byte key, byte scan, uint flags, UIntPtr extra);
    [DllImport("user32.dll")] private static extern bool ShowWindow(IntPtr hwnd, int command);
    [DllImport("user32.dll")] private static extern bool IsIconic(IntPtr hwnd);
    [DllImport("user32.dll", SetLastError=true)] private static extern bool RegisterHotKey(IntPtr hwnd, int id, uint modifiers, uint vk);
    [DllImport("user32.dll", SetLastError=true)] private static extern bool UnregisterHotKey(IntPtr hwnd, int id);
    [DllImport("kernel32.dll")] private static extern uint GetCurrentThreadId();

    public static bool Resize(IntPtr hwnd, int width, int height) {
        return SetWindowPos(hwnd, IntPtr.Zero, 0, 0, width, height, 0x16);
    }

    public static bool PutText(IntPtr hwnd, string text) {
        IntPtr result;
        return SendMessageTimeout(hwnd, 0x000c, IntPtr.Zero, text, 2, 2000, out result) != IntPtr.Zero && result != IntPtr.Zero;
    }

    public static bool Focus(IntPtr hwnd) {
        SetForegroundWindow(hwnd);
        if (GetForegroundWindow() == hwnd) return true;
        uint ignored;
        var foregroundThread = GetWindowThreadProcessId(GetForegroundWindow(), out ignored);
        var current = GetCurrentThreadId();
        if (foregroundThread == 0 || current == foregroundThread || !AttachThreadInput(current, foregroundThread, true))
            return false;
        try {
            SetForegroundWindow(hwnd);
            return GetForegroundWindow() == hwnd;
        } finally {
            AttachThreadInput(current, foregroundThread, false);
        }
    }

    public static bool SaveShortcut(IntPtr hwnd) {
        if (GetForegroundWindow() != hwnd) return false;
        keybd_event(0x11, 0x1d, 0, UIntPtr.Zero);
        keybd_event(0x53, 0x1f, 0, UIntPtr.Zero);
        keybd_event(0x53, 0x1f, 2, UIntPtr.Zero);
        keybd_event(0x11, 0x1d, 2, UIntPtr.Zero);
        return true;
    }

    public static bool ContextMenuKey(IntPtr hwnd) {
        if (GetForegroundWindow() != hwnd) return false;
        keybd_event(0x5D, 0x5D, 0, UIntPtr.Zero);
        keybd_event(0x5D, 0x5D, 2, UIntPtr.Zero);
        return true;
    }

    public static void Minimize(IntPtr hwnd) {
        ShowWindow(hwnd, 6);
    }

    public static bool Minimized(IntPtr hwnd) {
        return IsIconic(hwnd);
    }

    public static int HoldHotkey(uint modifiers, uint vk) {
        if (RegisterHotKey(IntPtr.Zero, 0x4A71, modifiers | 0x4000, vk)) return 0;
        return Marshal.GetLastWin32Error();
    }

    public static void ReleaseHotkey() {
        UnregisterHotKey(IntPtr.Zero, 0x4A71);
    }

    public static void PressCaptureHotkey(byte vk) {
        keybd_event(0x11, 0x1d, 0, UIntPtr.Zero);
        keybd_event(0x12, 0x38, 0, UIntPtr.Zero);
        keybd_event(0x10, 0x2a, 0, UIntPtr.Zero);
        keybd_event(vk, 0, 0, UIntPtr.Zero);
        keybd_event(vk, 0, 2, UIntPtr.Zero);
        keybd_event(0x10, 0x2a, 2, UIntPtr.Zero);
        keybd_event(0x12, 0x38, 2, UIntPtr.Zero);
        keybd_event(0x11, 0x1d, 2, UIntPtr.Zero);
    }

    public static IntPtr Dialog(int pid, string title) {
        var result = IntPtr.Zero;
        EnumWindows((hwnd, param) => {
            uint owner;
            GetWindowThreadProcessId(hwnd, out owner);
            if (owner != pid || !IsWindowVisible(hwnd) || Class(hwnd) != "#32770") return true;
            var text = new StringBuilder(240);
            GetWindowText(hwnd, text, text.Capacity);
            if (text.ToString() != title) return true;
            result = hwnd;
            return false;
        }, IntPtr.Zero);
        return result;
    }

    public static IntPtr Child(IntPtr parent, string cls, int id) {
        var result = IntPtr.Zero;
        EnumChildWindows(parent, (hwnd, param) => {
            if (Class(hwnd) != cls || (id != 0 && GetDlgCtrlID(hwnd) != id)) return true;
            result = hwnd;
            return false;
        }, IntPtr.Zero);
        return result;
    }

    private static string Class(IntPtr hwnd) {
        var name = new StringBuilder(240);
        GetClassName(hwnd, name, name.Capacity);
        return name.ToString();
    }
}
public static class AtlasSmokeCredential {
    [StructLayout(LayoutKind.Sequential, CharSet = CharSet.Unicode)]
    private struct Credential {
        public uint Flags, Type;
        public string Target, Comment;
        public System.Runtime.InteropServices.ComTypes.FILETIME Written;
        public uint Size;
        public IntPtr Blob;
        public uint Persist, AttributeCount;
        public IntPtr Attributes;
        public string TargetAlias, User;
    }

    [DllImport("advapi32.dll", CharSet = CharSet.Unicode, SetLastError = true)]
    private static extern bool CredWrite(ref Credential credential, uint flags);
    [DllImport("advapi32.dll", CharSet = CharSet.Unicode, SetLastError = true)]
    private static extern bool CredRead(string target, uint type, uint flags, out IntPtr credential);
    [DllImport("advapi32.dll", CharSet = CharSet.Unicode, SetLastError = true)]
    private static extern bool CredDelete(string target, uint type, uint flags);
    [DllImport("advapi32.dll")]
    private static extern void CredFree(IntPtr buffer);

    public static void Put(string target) {
        var fixture = Encoding.UTF8.GetBytes("synthetic-release-test");
        var memory = Marshal.AllocHGlobal(fixture.Length);
        try {
            Marshal.Copy(fixture, 0, memory, fixture.Length);
            var credential = new Credential { Type = 1, Target = target, Persist = 2,
                Size = (uint)fixture.Length, Blob = memory, User = "atlas-release-test" };
            if (!CredWrite(ref credential, 0)) throw new System.ComponentModel.Win32Exception();
        } finally { Marshal.FreeHGlobal(memory); }
    }

    public static bool Exists(string target) {
        IntPtr credential;
        if (CredRead(target, 1, 0, out credential)) {
            CredFree(credential);
            return true;
        }
        var error = Marshal.GetLastWin32Error();
        if (error == 1168) return false;
        throw new System.ComponentModel.Win32Exception(error);
    }

    public static void Remove(string target) {
        if (!CredDelete(target, 1, 0) && Marshal.GetLastWin32Error() != 1168)
            throw new System.ComponentModel.Win32Exception();
    }
}
'@
}

function Wait-For([scriptblock]$Probe, [string]$Message) {
    $seconds = if ($VisualOnly -or $MermaidOnly -or $EditorToolsOnly -or $AssistantCopyOnly -or $RecoveryOnly -or $QuickCaptureOnly) { 24 } else { 12 }
    $deadline = (Get-Date).AddSeconds($seconds)
    while ((Get-Date) -lt $deadline) {
        $result = & $Probe
        if ($result) { return $result }
        Start-Sleep -Milliseconds 100
    }
    if (($VisualOnly -or $MermaidOnly -or $GitOnly -or $AssistantOnly -or $EditorToolsOnly -or $AssistantCopyOnly -or $RecoveryOnly -or $QuickCaptureOnly) -and $window) {
        $snapshot = $window.FindAll([System.Windows.Automation.TreeScope]::Descendants, [System.Windows.Automation.Condition]::TrueCondition) |
            ForEach-Object { if ($_.Current.Name) { "$($_.Current.ControlType.ProgrammaticName): $($_.Current.Name)" } }
        Write-Host ($snapshot -join "`n")
    }
    throw $Message
}

function Find-UI([string]$Name, [System.Windows.Automation.ControlType]$Type) {
    $conditions = @(
        (New-Object System.Windows.Automation.PropertyCondition([System.Windows.Automation.AutomationElement]::NameProperty, $Name)),
        (New-Object System.Windows.Automation.PropertyCondition([System.Windows.Automation.AutomationElement]::ControlTypeProperty, $Type))
    )
    $condition = [System.Windows.Automation.AndCondition]::new($conditions[0], $conditions[1])
    return $window.FindFirst([System.Windows.Automation.TreeScope]::Descendants, $condition)
}

function Click-UI([string]$Name, [System.Windows.Automation.ControlType]$Type = [System.Windows.Automation.ControlType]::Button) {
    $element = Wait-For {
        $candidate = Find-UI $Name $Type
        if ($candidate -and $candidate.Current.IsEnabled) { $candidate }
    } "Missing or disabled button $Name"
    $pattern = $null
    if ($element.TryGetCurrentPattern([System.Windows.Automation.InvokePattern]::Pattern, [ref]$pattern)) {
        $pattern.Invoke()
    } elseif ($element.TryGetCurrentPattern([System.Windows.Automation.TogglePattern]::Pattern, [ref]$pattern)) {
        $pattern.Toggle()
    } else {
        if (-not [AtlasSmokeWindow]::Focus($mainHandle)) { throw "Atlas is not the foreground window before focusing $Name" }
        $element.SetFocus()
        if ([AtlasSmokeWindow]::GetForegroundWindow() -ne $mainHandle) {
            [void][AtlasSmokeWindow]::Focus($mainHandle)
        }
        if ([AtlasSmokeWindow]::GetForegroundWindow() -ne $mainHandle) { throw "Atlas is not the foreground window for $Name" }
        [System.Windows.Forms.SendKeys]::SendWait(' ')
    }
}

function Read-TreeHashes([string]$Directory) {
    Get-ChildItem -LiteralPath $Directory -Recurse -Force | ForEach-Object {
        $relative = $_.FullName.Substring($Directory.Length)
        if ($_.PSIsContainer) { "$relative /" }
        else { "$relative $((Get-FileHash -LiteralPath $_.FullName).Hash)" }
    } | Sort-Object
}

function Wait-Dialog {
    Wait-For {
        $handle = [AtlasSmokeWindow]::Dialog($atlas.Id, 'Открыть папку базы')
        if ($handle -ne [IntPtr]::Zero -and [AtlasSmokeWindow]::Child($handle, 'Button', 2) -ne [IntPtr]::Zero) { $handle }
    } 'The native dialog did not appear'
}

function Set-UIValue([string]$Name, [string]$Value) {
    $element = Wait-For {
        $inputElement = Find-UI $Name ([System.Windows.Automation.ControlType]::Edit)
        if ($inputElement) { $inputElement }
        elseif (Find-UI $Name ([System.Windows.Automation.ControlType]::ComboBox)) { Find-UI $Name ([System.Windows.Automation.ControlType]::ComboBox) }
        else { Find-UI $Name ([System.Windows.Automation.ControlType]::Spinner) }
    } "Missing input $Name"
    $pattern = $element.GetCurrentPattern([System.Windows.Automation.ValuePattern]::Pattern)
    $pattern.SetValue($Value)
}

function Fixture-Git([string]$Directory, [string[]]$Arguments) {
    if ($Directory -notin @($vaultPath, $barePath, $secondPath)) { throw 'Git fixture must be inside the temporary test directory' }
    $result = & git.exe -C $Directory @Arguments
    if ($LASTEXITCODE -ne 0) { throw "Git fixture command failed with exit code $LASTEXITCODE" }
    $result
}

function Start-AtlasTest([string]$Executable, [string]$Directory) {
    $running = Start-Process -FilePath $Executable -WorkingDirectory $Directory -PassThru
    $handle = Wait-For {
        $running.Refresh()
        if ($running.HasExited) { throw "Atlas exited with code $($running.ExitCode)" }
        if ($running.MainWindowHandle -ne [IntPtr]::Zero) { $running.MainWindowHandle }
    } 'The Atlas window did not appear'
    @{ Process = $running; Handle = $handle; UI = [System.Windows.Automation.AutomationElement]::FromHandle($handle) }
}

function Read-EditorText($Editor) {
    $pattern = $null
    if ($Editor.TryGetCurrentPattern([System.Windows.Automation.TextPattern]::Pattern, [ref]$pattern)) {
        return $pattern.DocumentRange.GetText(-1)
    }
    if ($Editor.TryGetCurrentPattern([System.Windows.Automation.ValuePattern]::Pattern, [ref]$pattern)) {
        return $pattern.Current.Value
    }
    throw 'The editor text is unavailable through UI Automation'
}

function Send-EditorKeys($Editor, [string[]]$Keys) {
    if (-not [AtlasSmokeWindow]::Focus($mainHandle)) { throw 'The test window could not receive keyboard input' }
    $Editor.SetFocus()
    foreach ($key in $Keys) {
        [System.Windows.Forms.SendKeys]::SendWait($key)
    }
}

# WebView2 can report UIA focus before the DOM focus settles, and tree reloads
# invalidate cached element references; re-find the row and retry the key
# until the expected element appears instead of trusting a single SendKeys.
function Invoke-TreeKey([scriptblock]$Find, [scriptblock]$Key, [scriptblock]$Expected, [string]$Message) {
    foreach ($attempt in 1..5) {
        $row = & $Find
        if ($row) {
            if (-not [AtlasSmokeWindow]::Focus($mainHandle)) { throw 'Atlas is not the foreground window' }
            try { $row.SetFocus() } catch { Start-Sleep -Milliseconds 200; continue }
            Start-Sleep -Milliseconds 250
            & $Key
        }
        $deadline = (Get-Date).AddSeconds(3)
        while ((Get-Date) -lt $deadline) {
            if (& $Expected) { return }
            Start-Sleep -Milliseconds 100
        }
    }
    throw $Message
}

function Install-AtlasTest([string]$Package, [string]$Directory) {
    $file = Get-Item -LiteralPath $Package
    $sumFile = Join-Path $file.DirectoryName 'SHA256SUMS.txt'
    $expected = ((Get-Content -Raw -LiteralPath $sumFile).Trim() -split '\s+')[0]
    if ($expected -notmatch '^[A-Fa-f0-9]{64}$' -or
        $expected -ne (Get-FileHash -LiteralPath $file.FullName -Algorithm SHA256).Hash) {
        throw 'Package SHA-256 verification failed'
    }
    $setup = Start-Process -FilePath $file.FullName -ArgumentList "/S /D=$Directory" -WindowStyle Hidden -PassThru
    if (-not $setup.WaitForExit(60000) -or $setup.ExitCode -ne 0) { throw 'Test installer failed' }
    $installed = Get-Item -LiteralPath (Join-Path $Directory 'Atlas.exe')
    $registration = Get-ItemProperty -LiteralPath 'HKCU:/Software/Microsoft/Windows/CurrentVersion/Uninstall/AtlasDesktop'
    if ($registration.DisplayVersion -ne $file.VersionInfo.ProductVersion -or $registration.InstallLocation -ne $Directory) {
        throw 'Unexpected installed version or path'
    }
    $installed
}

function Get-AtlasIconSignature([string]$Path) {
    Add-Type -AssemblyName System.Drawing
    $icon = [Drawing.Icon]::ExtractAssociatedIcon((Resolve-Path -LiteralPath $Path).Path)
    try {
        $bitmap = $icon.ToBitmap()
        try {
            $pixels = foreach ($y in 0..($bitmap.Height - 1)) {
                foreach ($x in 0..($bitmap.Width - 1)) { $bitmap.GetPixel($x, $y).ToArgb() }
            }
            "$($bitmap.Width)x$($bitmap.Height):$($pixels -join ',')"
        } finally { $bitmap.Dispose() }
    } finally { $icon.Dispose() }
}

function Assert-AtlasPackageIcons([string]$Package, [string]$Executable, [string]$Uninstaller, [string]$Shortcut) {
    $expected = Get-AtlasIconSignature $Package
    if ((Get-AtlasIconSignature $Executable) -cne $expected -or (Get-AtlasIconSignature $Uninstaller) -cne $expected) {
        throw 'Installer, executable and uninstaller icons differ'
    }
    $shell = New-Object -ComObject WScript.Shell
    try {
        if (!(Test-Path -LiteralPath $Shortcut) -or $shell.CreateShortcut($Shortcut).TargetPath -ne $Executable) {
            throw 'The installed shortcut does not use the packaged application'
        }
    } finally { [void][Runtime.InteropServices.Marshal]::FinalReleaseComObject($shell) }
    'PASS installer, executable, uninstaller and shortcut icon resources'
}

function Assert-CleanReleaseEnvironment {
    $os = Get-CimInstance Win32_OperatingSystem
    if ([int]$os.BuildNumber -lt 22000 -or
        [Runtime.InteropServices.RuntimeInformation]::OSArchitecture -ne 'X64') {
        throw 'Clean T16 requires Windows 11 x64'
    }
    if (Test-Path -LiteralPath (Join-Path $env:LOCALAPPDATA 'Atlas')) {
        throw 'Clean T16 requires a Windows profile without existing Atlas data'
    }
    $toolNames = 'go.exe', 'node.exe', 'wails.exe', 'git.exe', 'java.exe', 'dot.exe', 'plantuml.exe', 'ollama.exe', 'llama-server.exe'
    $commands = @(Get-Command $toolNames -ErrorAction SilentlyContinue | Select-Object -ExpandProperty Name)
    $uninstallKeys = 'HKLM:/Software/Microsoft/Windows/CurrentVersion/Uninstall',
        'HKLM:/Software/WOW6432Node/Microsoft/Windows/CurrentVersion/Uninstall',
        'HKCU:/Software/Microsoft/Windows/CurrentVersion/Uninstall'
    $packages = @(Get-ChildItem -LiteralPath $uninstallKeys -ErrorAction SilentlyContinue |
        ForEach-Object { (Get-ItemProperty -LiteralPath $_.PSPath -Name DisplayName -ErrorAction SilentlyContinue).DisplayName } |
        Where-Object { $_ -match '^(Go Programming Language|Node\.js|Git( version|$)|Java\b|Liberica\b|OpenJDK\b|Eclipse Temurin\b|Microsoft Build of OpenJDK\b|Graphviz\b|PlantUML\b|Ollama\b|LM Studio\b)' })
    if ($commands.Count -or $packages.Count) {
        $tools = ($commands + $packages | Sort-Object -Unique) -join ', '
        throw "Clean T16 prerequisite failed. Found development tools or model software: $tools"
    }
}

function Assert-AtlasSearch([string]$Query, [string]$ExpectedResult) {
    Wait-For { Find-UI 'Индекс готов' ([System.Windows.Automation.ControlType]::Text) } 'The profile index did not finish' | Out-Null
    Click-UI 'Поиск'
    Set-UIValue 'Запрос поиска' $Query
    Wait-For {
        $condition = [Windows.Automation.PropertyCondition]::new([Windows.Automation.AutomationElement]::ControlTypeProperty,
            [Windows.Automation.ControlType]::Button)
        $window.FindAll([Windows.Automation.TreeScope]::Descendants, $condition) |
            Where-Object { $_.Current.Name -match $ExpectedResult } | Select-Object -First 1
    } "The expected result did not appear for $Query" | Out-Null
    Click-UI 'Закрыть поиск'
}

$upgrade = $PreviousInstaller -or $UpgradeInstaller
if (($upgrade -and (!$PreviousInstaller -or !$UpgradeInstaller -or $CleanInstaller)) -or ($RequireCleanEnvironment -and !$CleanInstaller)) {
    throw 'Provide either -CleanInstaller with optional -RequireCleanEnvironment, or both upgrade package paths'
}
if ($RepairOnly -and !$CleanInstaller) { throw 'RepairOnly requires the installer path' }
if ($RequireCleanEnvironment) { Assert-CleanReleaseEnvironment }

$root = Join-Path ([System.IO.Path]::GetTempPath()) ('atlas-smoke-' + [guid]::NewGuid().ToString('N'))
$vaultPath = Join-Path $root 'vault'
$barePath = Join-Path $root 'remote.git'
$secondPath = Join-Path $root 'second'
$profilePath = Join-Path $root 'local'
$atlas = $null
$network = $null
$assistantServer = $null
$originalLocal = $env:LOCALAPPDATA
$originalPath = $env:PATH
$testUninstaller = $null
$testCredentials = @()
try {
    New-Item -ItemType Directory -Path $root, $profilePath | Out-Null
    Copy-Item -LiteralPath (Resolve-Path -LiteralPath 'tests/fixtures/training').Path -Destination $vaultPath -Recurse
    if ($MermaidOnly) {
        $mermaidNote = Join-Path $vaultPath '01 Mermaid.md'
        $mermaidFixture = @(
            '# Диаграмма', '', '```mermaid', 'sequenceDiagram',
            '  participant A as Учёт', '  participant D as БД учёта',
            '  participant R as Отправитель', '  participant B as Брокер',
            '  participant H as История', '  A->>D: Запись события',
            '  R->>D: Прочитать событие', '  R->>B: Передать снимок',
            '  B-->>R: Подтвердить приём', '  B->>H: Доставить снимок',
            '  H-->>B: Подтвердить фиксацию', '```', '', 'Конец.'
        ) -join "`n"
        [IO.File]::WriteAllText($mermaidNote, $mermaidFixture, [Text.UTF8Encoding]::new($false))
    }
    if ($LivePreviewOnly) {
        $liveNote = Join-Path $vaultPath '01 Live Preview.md'
        $fixture = @(
            '---', 'kind: pattern', 'aliases: [DLQ, Очередь]', '---', '# Очередь необработанных сообщений', '',
            '[[00 Главная|Каталог]]', '', '> [!note] Задача', '> Изолировать необработанные сообщения.', '', 'Конец.'
        ) -join "`r`n"
        [IO.File]::WriteAllText($liveNote, $fixture + "`r`n", [Text.UTF8Encoding]::new($true))
        [IO.File]::WriteAllText((Join-Path $vaultPath '02 Broken YAML.md'), "---`nkind: [unclosed`n---`n# Текст`n")
        $paragraph = ('Plain text for the scrolling test. ' * 14) + "`n`n"
        foreach ($size in @(8KB, 5MB)) {
            $content = $paragraph * [Math]::Floor(($size - 256) / $paragraph.Length)
            [IO.File]::WriteAllText((Join-Path $vaultPath ("Size $size.md")), "# Sample`n`n" + $content + "Tail.`n")
        }
    }
    if ($EditorToolsOnly) {
        $toolsNote = Join-Path $vaultPath '01 Editor Tools.md'
        $toolsFixture = @(
            '# Сравнение', '', '```java', 'public void main() {', '  int count = 3;', '}', '```', '',
            '| Вход | Только проверка ID | Сравнение полных снимков по версии |', '| --- | --- | --- |',
            '| A · 3 | Принять 3 | Создать строку версии 3 |', '| B · 5 | Принять 5 | Обновить до 5 |',
            '| C · 4 | Принять 4 | Оставить 5 |', '', '```python', 'return 3', '```', '',
            '```mermaid', 'flowchart LR', 'A --> B', '```', '', '```puml', 'A -> B', '```', '', 'Конец.'
        ) -join "`n"
        [IO.File]::WriteAllText($toolsNote, $toolsFixture, [Text.UTF8Encoding]::new($false))
    }
    if ($FileOperationsOnly) {
        $utf8 = [Text.UTF8Encoding]::new($false)
        [IO.File]::WriteAllText((Join-Path $vaultPath '01 Ссылка.md'), "[[02 Цель]]`n[md](02%20Цель.md)`n", $utf8)
        [IO.File]::WriteAllText((Join-Path $vaultPath '02 Цель.md'), "# Цель`n", $utf8)
        [IO.File]::WriteAllText((Join-Path $vaultPath '03 Перенос.md'), "# Перенос`nСодержимое для вкладки.`n", $utf8)
        New-Item -ItemType Directory -Path (Join-Path $vaultPath 'Операции') | Out-Null
        [IO.File]::WriteAllText((Join-Path $vaultPath 'Операции/Вложенная.md'), "# Вложенная`n", $utf8)
    }
    if ($VisualOnly) {
        if (($Java -or $PlantUML -or $PlantUMLVersion) -and !($Java -and $PlantUML -and $PlantUMLVersion)) { throw 'Specify all external renderer parameters together' }
        $network = [Net.Sockets.TcpListener]::new([Net.IPAddress]::Loopback, 0)
        $network.Start()
        $endpoint = "http://127.0.0.1:$($network.LocalEndpoint.Port)/preview-check"
        $utf8 = [Text.UTF8Encoding]::new($false)
        $fixture = @'
---
title: Встроенные схемы
---
# Встроенные схемы

```mermaid
flowchart LR
  A[Первый] --> B[Второй]
```

```puml
Alice -> Bob: Пример
```

![[Схемы/Поток.mmd]]

![[Схемы/Запрос.puml]]
'@
        [IO.File]::WriteAllText((Join-Path $vaultPath '01 Встроенные.md'), $fixture, $utf8)
        $broken = @'
---
title: Ошибка схемы
---
# Ошибка схемы
```puml
participant Bob
Alice -> Bob: Привет
invalid declaration xx
```
'@
        [IO.File]::WriteAllText((Join-Path $vaultPath '02 Ошибка.md'), $broken, $utf8)
        [IO.File]::WriteAllText((Join-Path $vaultPath 'Требует Graphviz.puml'), "@startdot`ndigraph G {`nA -> B`n}`n@enddot", $utf8)
        [IO.File]::WriteAllText((Join-Path $vaultPath 'Классы.plantuml'), "@startuml`nclass Заказ`nclass Клиент`nЗаказ --> Клиент`n@enduml", $utf8)
        $asset = @"
<svg xmlns="http://www.w3.org/2000/svg" width="64" height="32"><image href="$endpoint"/><rect width="64" height="32" fill="#5447bd"/></svg>
"@
        [IO.File]::WriteAllText((Join-Path $vaultPath 'Вложения/Контур.svg'), $asset, $utf8)
        [IO.File]::WriteAllText((Join-Path $vaultPath 'Большой.svg'), '<svg xmlns="http://www.w3.org/2000/svg" width="20000" height="20000"/>', $utf8)
        [IO.File]::AppendAllText((Join-Path $vaultPath '00 Главная.md'), "`n![Внешняя]($endpoint)`n", $utf8)
    }
    $before = Read-TreeHashes $vaultPath
    $lifecycle = $upgrade -or $CleanInstaller
    if ($lifecycle) {
        $registration = 'HKCU:/Software/Microsoft/Windows/CurrentVersion/Uninstall/AtlasDesktop'
        $shortcut = Join-Path ([Environment]::GetFolderPath('Programs')) 'Атлас.lnk'
        if ((Test-Path -LiteralPath $registration) -or (Test-Path -LiteralPath $shortcut)) {
            throw 'The test requires an account without an existing Atlas installer registration or shortcut'
        }
        $testInstall = Join-Path $root 'install'
        $testUninstaller = Join-Path $testInstall 'uninstall.exe'
        $firstInstaller = if ($upgrade) { $PreviousInstaller } else { $CleanInstaller }
        $installedApp = Install-AtlasTest $firstInstaller $testInstall
        $AtlasExe = $installedApp.FullName
        if ($RepairOnly) {
            $jar = Join-Path $testInstall 'renderers/plantuml.jar'
            $hash = (Get-FileHash -LiteralPath $jar).Hash
            Remove-Item -LiteralPath $jar -Force
            $installedApp = Install-AtlasTest $CleanInstaller $testInstall
            if ((Get-FileHash -LiteralPath $jar).Hash -ne $hash) { throw 'Repair did not restore the renderer' }
            $userFile = Join-Path $testInstall 'renderers/keep-user-document.txt'
            [IO.File]::WriteAllText($userFile, 'keep')
            $uninstall = Start-Process -FilePath $testUninstaller -ArgumentList '/S' -WindowStyle Hidden -PassThru
            if (-not $uninstall.WaitForExit(60000) -or $uninstall.ExitCode -ne 0) { throw 'Repair test uninstall failed' }
            Wait-For { !(Test-Path -LiteralPath $jar) -and !(Test-Path -LiteralPath $registration) } 'Renderer files survived uninstall' | Out-Null
            if (!(Test-Path -LiteralPath $userFile)) { throw 'Uninstall removed the unrelated file in renderer directory' }
            'PASS repair of partially missing renderer bundle and uninstall preserves unrelated files'
            return
        }
    }
    $env:LOCALAPPDATA = $profilePath
    if ($VisualOnly -and !$Java) { $env:PATH = "$env:SystemRoot\System32;$env:SystemRoot" }
    $atlas = Start-Process -FilePath (Resolve-Path -LiteralPath $AtlasExe).Path -WorkingDirectory $vaultPath -PassThru
    $mainHandle = Wait-For {
        $atlas.Refresh()
        if ($atlas.HasExited) { throw "Atlas exited with code $($atlas.ExitCode)" }
        if ($atlas.MainWindowHandle -ne [IntPtr]::Zero) { $atlas.MainWindowHandle }
    } 'The Atlas window did not appear'
    $window = [System.Windows.Automation.AutomationElement]::FromHandle($mainHandle)
    if ($Width -gt 0 -and $Height -gt 0 -and !$GitOnly) {
        if (-not [AtlasSmokeWindow]::Resize($mainHandle, $Width, $Height)) { throw 'Could not resize the test window' }
        "Atlas window test at ${Width}x${Height}, DPI $([AtlasSmokeWindow]::GetDpiForWindow($mainHandle))"
    }

    Click-UI 'Выбрать папку'
    $picker = Wait-Dialog
    $cancel = [AtlasSmokeWindow]::Child($picker, 'Button', 2)
    [AtlasSmokeWindow]::PostMessage($picker, 0x111, [IntPtr]2, $cancel) | Out-Null
    Wait-For { [AtlasSmokeWindow]::Dialog($atlas.Id, 'Открыть папку базы') -eq [IntPtr]::Zero } 'Cancelling the folder picker failed' | Out-Null
    Wait-For { Find-UI 'Папка не выбрана' ([System.Windows.Automation.ControlType]::Text) } 'The initial state changed after cancellation' | Out-Null
    'PASS native folder dialog cancellation'

    Click-UI 'Выбрать папку'
    $picker = Wait-Dialog
    $okay = [AtlasSmokeWindow]::Child($picker, 'Button', 1)
    if ($okay -eq [IntPtr]::Zero) { throw 'The folder picker confirmation button is unavailable' }
    [AtlasSmokeWindow]::PostMessage($okay, 0xf5, [IntPtr]::Zero, [IntPtr]::Zero) | Out-Null
    $catalogue = Join-Path $profilePath 'Atlas/profiles.json'
    Wait-For { Test-Path -LiteralPath $catalogue } 'The temporary profile was not registered' | Out-Null
    $opened = (Get-Content -Raw -Encoding utf8 -LiteralPath $catalogue | ConvertFrom-Json).profiles
    if ($opened.Count -ne 1 -or $opened[0].path -ne $vaultPath) { throw 'The folder picker did not select the synthetic fixture' }
    Wait-For { Find-UI 'Решение о периоде' ([System.Windows.Automation.ControlType]::Button) } 'The selected Markdown fixture did not appear in WebView2' | Out-Null
    if (Compare-Object $before (Read-TreeHashes $vaultPath)) { throw 'Viewing changed the fixture' }
    'PASS native WebView2 -> Wails -> Go -> NTFS read and T01 hashes'

    if ($QuickCaptureOnly) {
        $text = [System.Windows.Automation.ControlType]::Text
        $edit = [System.Windows.Automation.ControlType]::Edit
        $button = [System.Windows.Automation.ControlType]::Button
        $profileDir = Join-Path (Join-Path $profilePath 'Atlas/vaults') $opened[0].vaultId
        $configFile = Join-Path $profileDir 'config.json'
        $other = $null
        try {
            Click-UI 'Заметки'
            Wait-For { Find-UI 'Настройки заметок' $text } 'The notes settings dialog did not open' | Out-Null
            Set-UIValue 'Глобальное сочетание' 'Ctrl+Alt+Shift+N'
            Click-UI 'Сохранить настройки'
            Wait-For { Find-UI 'Настройки заметок сохранены.' $text } 'The capture hotkey was not saved' | Out-Null
            Click-UI 'Закрыть'
            Wait-For { -not (Find-UI 'Настройки заметок' $text) } 'The notes settings dialog did not close' | Out-Null
            $config = Get-Content -Raw -Encoding utf8 -LiteralPath $configFile | ConvertFrom-Json
            if ($config.notes.hotkey -ne 'Ctrl+Alt+Shift+N') { throw 'The capture hotkey was not persisted in the profile' }

            $otherScript = "Add-Type -AssemblyName System.Windows.Forms; `$f = New-Object System.Windows.Forms.Form; `$f.Text = 'Atlas capture target'; `$f.Width = 420; `$f.Height = 220; [void]`$f.ShowDialog()"
            $other = Start-Process powershell.exe -ArgumentList '-NoProfile', '-STA', '-WindowStyle', 'Hidden', '-Command', $otherScript -PassThru
            $otherHandle = Wait-For {
                $other.Refresh()
                if ($other.HasExited) { throw "The foreground helper exited with code $($other.ExitCode)" }
                if ($other.MainWindowHandle -ne [IntPtr]::Zero) { $other.MainWindowHandle }
            } 'The second application window did not appear'
            if (-not [AtlasSmokeWindow]::Focus($otherHandle)) { throw 'The second application window could not receive focus' }
            [AtlasSmokeWindow]::Minimize($mainHandle)
            Wait-For { [AtlasSmokeWindow]::Minimized($mainHandle) -and [AtlasSmokeWindow]::GetForegroundWindow() -eq $otherHandle } 'Atlas was not minimized behind the second window' | Out-Null
            [AtlasSmokeWindow]::PressCaptureHotkey(0x4E)
            Wait-For { -not [AtlasSmokeWindow]::Minimized($mainHandle) -and [AtlasSmokeWindow]::GetForegroundWindow() -eq $mainHandle } 'The global hotkey did not restore and focus Atlas' | Out-Null
            Wait-For { Find-UI 'Быстрый захват' $text } 'The quick capture form did not open from the global hotkey' | Out-Null
            $capture = Wait-For {
                $candidate = Find-UI 'Текст захвата' $edit
                if ($candidate -and $candidate.Current.HasKeyboardFocus) { $candidate }
            } 'The quick capture text field did not receive keyboard focus'
            $marker = 'atlas-native-capture-' + [guid]::NewGuid().ToString('N')
            [System.Windows.Forms.SendKeys]::SendWait($marker)
            Start-Sleep -Milliseconds 200
            [System.Windows.Forms.SendKeys]::SendWait('^{ENTER}')
            $inbox = Join-Path $vaultPath 'Inbox'
            $captureFile = Wait-For {
                if (Test-Path -LiteralPath $inbox) {
                    Get-ChildItem -LiteralPath $inbox -File | Where-Object { [IO.File]::ReadAllText($_.FullName) -ceq $marker } | Select-Object -First 1
                }
            } 'The capture sent from the hotkey did not reach disk'
            if ([IO.File]::ReadAllText($captureFile.FullName) -cne $marker) { throw 'The capture text changed on disk' }
            Wait-For { -not (Find-UI 'Быстрый захват' $text) } 'The quick capture form did not close after sending' | Out-Null
            'PASS native hotkey call from another window, minimized restore, focus and UI -> Go -> NTFS capture'

            $conflict = [AtlasSmokeWindow]::HoldHotkey(0x7, 0x4B)
            if ($conflict -ne 0) { throw "Could not reserve the conflict hotkey: $conflict" }
            try {
                Click-UI 'Заметки'
                Wait-For { Find-UI 'Настройки заметок' $text } 'The notes settings dialog did not reopen' | Out-Null
                Set-UIValue 'Глобальное сочетание' 'Ctrl+Alt+Shift+K'
                Click-UI 'Сохранить настройки'
                Wait-For {
                    $window.FindAll([System.Windows.Automation.TreeScope]::Descendants, [System.Windows.Automation.Condition]::TrueCondition) |
                        Where-Object { $_.Current.ControlType -eq $text -and $_.Current.Name -match 'Не удалось зарегистрировать сочетание' } |
                        Select-Object -First 1
                } 'The hotkey conflict was not reported' | Out-Null
                $config = Get-Content -Raw -Encoding utf8 -LiteralPath $configFile | ConvertFrom-Json
                if ($config.notes.hotkey -ne 'Ctrl+Alt+Shift+N') { throw 'The conflict replaced the working hotkey setting' }
            } finally {
                [AtlasSmokeWindow]::ReleaseHotkey()
            }
            Click-UI 'Закрыть'
            Wait-For { -not (Find-UI 'Настройки заметок' $text) } 'The notes settings dialog did not close after conflict' | Out-Null
            if (-not [AtlasSmokeWindow]::Focus($mainHandle)) { throw 'The Atlas window could not be focused after conflict' }
            Wait-For { [AtlasSmokeWindow]::GetForegroundWindow() -eq $mainHandle } 'Atlas did not become foreground after conflict' | Out-Null
            [AtlasSmokeWindow]::PressCaptureHotkey(0x4E)
            Wait-For { Find-UI 'Быстрый захват' $text } 'The previous working hotkey stopped working after a conflict' | Out-Null
            [System.Windows.Forms.SendKeys]::SendWait('{ESC}')
            Wait-For { -not (Find-UI 'Быстрый захват' $text) } 'Escape did not close the quick capture form' | Out-Null

            Click-UI 'Заметки'
            Wait-For { Find-UI 'Настройки заметок' $text } 'The notes settings dialog did not open for the new hotkey' | Out-Null
            Set-UIValue 'Глобальное сочетание' 'Ctrl+Alt+Shift+K'
            Click-UI 'Сохранить настройки'
            Wait-For { Find-UI 'Настройки заметок сохранены.' $text } 'The free hotkey was not saved' | Out-Null
            Click-UI 'Закрыть'
            Wait-For { -not (Find-UI 'Настройки заметок' $text) } 'The notes settings dialog did not close after saving' | Out-Null
            $config = Get-Content -Raw -Encoding utf8 -LiteralPath $configFile | ConvertFrom-Json
            if ($config.notes.hotkey -ne 'Ctrl+Alt+Shift+K') { throw 'The new free hotkey was not persisted' }

            Click-UI 'Закрыть базу'
            Wait-For { Find-UI 'Локальная база знаний' $text } 'Closing the vault did not return to the start screen' | Out-Null
            $released = [AtlasSmokeWindow]::HoldHotkey(0x7, 0x4B)
            if ($released -ne 0) { throw "Closing the vault did not release the global hotkey: $released" }
            [AtlasSmokeWindow]::ReleaseHotkey()
            'PASS native hotkey conflict, preservation and release on vault close'

            [AtlasSmokeWindow]::PostMessage($mainHandle, 0x10, [IntPtr]::Zero, [IntPtr]::Zero) | Out-Null
            if (-not $atlas.WaitForExit(8000)) { throw 'Atlas did not close normally after quick capture smoke' }
        } finally {
            [AtlasSmokeWindow]::ReleaseHotkey()
            if ($other -and -not $other.HasExited) {
                Stop-Process -Id $other.Id -Force -ErrorAction SilentlyContinue
            }
        }
        return
    }

    if ($RecoveryOnly) {
        $text = [System.Windows.Automation.ControlType]::Text
        $edit = [System.Windows.Automation.ControlType]::Edit
        $button = [System.Windows.Automation.ControlType]::Button
        $checkbox = [System.Windows.Automation.ControlType]::CheckBox
        $serviceDir = Join-Path (Join-Path $profilePath 'Atlas/vaults') $opened[0].vaultId
        $draftsDir = Join-Path $serviceDir 'drafts'
        $recoveryDir = Join-Path $serviceDir 'recovery'
        $layoutFile = Join-Path $serviceDir 'layout.json'
        $notePath = Join-Path $vaultPath '00 Главная.md'

        function Stop-CrashProcess {
            if ($atlas -and -not $atlas.HasExited) {
                $oldPid = $atlas.Id
                Stop-Process -Id $oldPid -Force
                if (-not $atlas.WaitForExit(8000)) { throw 'Forced process stop did not finish' }
                foreach ($child in @(Get-CimInstance Win32_Process -Filter "ParentProcessId=$oldPid" -ErrorAction SilentlyContinue)) {
                    Stop-Process -Id $child.ProcessId -Force -ErrorAction SilentlyContinue
                }
                Start-Sleep -Milliseconds 2500
            }
        }
        function Restart-CrashAtlas {
            $running = Start-AtlasTest $AtlasExe $vaultPath
            Set-Variable -Name atlas -Value $running.Process -Scope 1
            Set-Variable -Name mainHandle -Value $running.Handle -Scope 1
            Set-Variable -Name window -Value $running.UI -Scope 1
            Click-UI 'Выбрать папку'
            $picker = Wait-Dialog
            $okay = [AtlasSmokeWindow]::Child($picker, 'Button', 1)
            if ($okay -eq [IntPtr]::Zero) { throw 'The folder picker confirmation button is unavailable' }
            [AtlasSmokeWindow]::PostMessage($okay, 0xf5, [IntPtr]::Zero, [IntPtr]::Zero) | Out-Null
            Wait-For { Find-UI 'Закрыть базу' $button } 'The test vault did not reopen after the crash' | Out-Null
        }
        function Clear-ServiceTransient([switch]$KeepLayout) {
            foreach ($directory in $draftsDir, $recoveryDir) {
                if (Test-Path -LiteralPath $directory) {
                    Get-ChildItem -LiteralPath $directory -Force | Remove-Item -Force -Recurse
                }
            }
            if (-not $KeepLayout -and (Test-Path -LiteralPath $layoutFile)) {
                Remove-Item -LiteralPath $layoutFile -Force
            }
        }
        function Edit-NoteToken([string]$Token) {
            Click-UI 'Правка'
            $editor = Wait-For { Find-UI 'Исходник заметки' $edit } 'The editable note did not appear'
            foreach ($attempt in 1..6) {
                if ((Read-EditorText $editor).Contains($Token)) { return }
                if (-not [AtlasSmokeWindow]::Focus($mainHandle)) { throw 'Atlas is not the foreground window for editing' }
                try { $editor.SetFocus() } catch { }
                Start-Sleep -Milliseconds 350
                [System.Windows.Forms.SendKeys]::SendWait('^{END}')
                [System.Windows.Forms.SendKeys]::SendWait($Token)
                Start-Sleep -Milliseconds 500
            }
            throw "The token $Token did not reach the editor"
        }
        function Draft-Contains([string]$Token) {
            @(Get-ChildItem -LiteralPath $draftsDir -Filter '*.json' -ErrorAction SilentlyContinue |
                Where-Object { (Get-Content -Raw -Encoding utf8 -LiteralPath $_.FullName).Contains($Token) }).Count -gt 0
        }

        # 1. Forced termination after a draft write but before any autosave.
        Edit-NoteToken 'draftcrash'
        Wait-For { Draft-Contains 'draftcrash' } 'The draft did not reach the profile before the crash' | Out-Null
        if ([IO.File]::ReadAllText($notePath).Contains('draftcrash')) { throw 'Draft scenario changed the source before autosave' }
        Stop-CrashProcess
        Restart-CrashAtlas
        Wait-For { Find-UI 'Восстановить в редакторе' $button } 'The recoverable draft was not offered after restart' | Out-Null
        if (-not (Draft-Contains 'draftcrash')) { throw 'The draft was lost after forced termination' }
        if (Compare-Object $before (Read-TreeHashes $vaultPath)) { throw 'Draft recovery changed the fixture before restore' }
        'PASS native crash after draft keeps source untouched and offers recovery'

        # Prepare a trusted Git repository and enable autosave for the remaining points.
        Stop-CrashProcess
        Clear-ServiceTransient
        Fixture-Git $vaultPath @('init', '--initial-branch=main') | Out-Null
        Fixture-Git $vaultPath @('config', '--local', 'user.name', 'Atlas Recovery Test')
        Fixture-Git $vaultPath @('config', '--local', 'user.email', 'atlas@example.invalid')
        Fixture-Git $vaultPath @('config', '--local', 'commit.gpgsign', 'false')
        Fixture-Git $vaultPath @('config', '--local', 'core.autocrlf', 'false')
        Fixture-Git $vaultPath @('add', '--all')
        Fixture-Git $vaultPath @('commit', '-q', '-m', 'initial recovery fixture') | Out-Null
        $initialHead = Fixture-Git $vaultPath @('rev-parse', 'HEAD')

        Restart-CrashAtlas
        Click-UI 'Git'
        Click-UI 'Подключить репозиторий'
        Click-UI 'Доверять репозиторию'
        $autoCommitBox = Wait-For { Find-UI 'Коммитить при сохранении' $checkbox } 'The save auto-commit checkbox did not appear'
        $autoCommitBox.GetCurrentPattern([System.Windows.Automation.TogglePattern]::Pattern).Toggle()
        Click-UI 'Сохранить настройки автокоммита'
        Click-UI 'Закрыть Git'
        Wait-For { -not (Find-UI 'Сохранить настройки автокоммита' $button) } 'The Git panel did not close' | Out-Null

        Click-UI 'Настройки'
        $autoSaveBox = Wait-For { Find-UI 'Автосохранение после паузы ввода' $checkbox } 'The auto-save checkbox did not appear'
        $autoSaveBox.GetCurrentPattern([System.Windows.Automation.TogglePattern]::Pattern).Toggle()
        Set-UIValue 'Задержка, с' '2'
        Click-UI 'Сохранить настройки'
        Wait-For { Find-UI 'Настройки автосохранения сохранены.' $text } 'The auto-save settings were not saved' | Out-Null
        Click-UI 'Закрыть'
        Wait-For { -not (Find-UI 'Настройки автосохранения сохранены.' $text) } 'The auto-save settings dialog did not close' | Out-Null

        # 2. Forced termination after autosave wrote the file but before the batch window committed.
        Edit-NoteToken 'autosavecrash'
        Wait-For { [IO.File]::ReadAllText($notePath).Contains('autosavecrash') } 'Autosave did not reach the source file' | Out-Null
        Wait-For { -not (Draft-Contains 'autosavecrash') } 'The confirmed autosave did not clear its draft' | Out-Null
        if ((Fixture-Git $vaultPath @('rev-parse', 'HEAD')) -ne $initialHead) { throw 'Autosave committed before the batch window ended' }
        Stop-CrashProcess
        Restart-CrashAtlas
        if ([IO.File]::ReadAllText($notePath) -notmatch 'autosavecrash' -or
            (Fixture-Git $vaultPath @('rev-parse', 'HEAD')) -ne $initialHead) {
            throw 'Restart after autosave lost the file or created a false auto-commit'
        }
        'PASS native crash after autosave preserves the file and avoids a false commit'

        # 3. Forced termination during the 60-second batching window after two autosaves.
        Edit-NoteToken 'batchwindowtoken'
        Wait-For { [IO.File]::ReadAllText($notePath).Contains('batchwindowtoken') } 'The second autosave did not reach the source file' | Out-Null
        if ((Fixture-Git $vaultPath @('rev-parse', 'HEAD')) -ne $initialHead) { throw 'Batch window committed immediately' }
        Stop-CrashProcess
        Restart-CrashAtlas
        if ([IO.File]::ReadAllText($notePath) -notmatch 'batchwindowtoken' -or
            (Fixture-Git $vaultPath @('rev-parse', 'HEAD')) -ne $initialHead) {
            throw 'Restart after the batch window lost the file or retried the commit'
        }
        Start-Sleep -Milliseconds 1200
        if ((Fixture-Git $vaultPath @('rev-parse', 'HEAD')) -ne $initialHead) { throw 'Pending batch retried after restart' }
        'PASS native crash during the batch window preserves files without retrying the commit'

        # 4. Forced termination after periodic layout write restores the layout and assistant draft.
        Stop-CrashProcess
        Clear-ServiceTransient
        Restart-CrashAtlas
        Click-UI 'Правка'
        Wait-For { Find-UI 'Исходник заметки' $edit } 'The edit mode did not appear for the layout scenario' | Out-Null
        Click-UI 'Ассистент'
        Set-UIValue 'Вопрос' 'layoutcrashquestion'
        Wait-For {
            (Test-Path -LiteralPath $layoutFile) -and
            (Get-Content -Raw -Encoding utf8 -LiteralPath $layoutFile).Contains('layoutcrashquestion')
        } 'Periodic layout did not persist the assistant draft' | Out-Null
        $layout = Get-Content -Raw -Encoding utf8 -LiteralPath $layoutFile | ConvertFrom-Json
        if ($layout.schemaVersion -ne 2 -or $layout.assistantDraft.question -ne 'layoutcrashquestion') {
            throw 'The persisted layout version or assistant draft is incomplete'
        }
        $layoutBefore = Get-FileHash -LiteralPath $layoutFile -Algorithm SHA256
        Stop-CrashProcess
        Restart-CrashAtlas
        Wait-For { Find-UI 'Исходник заметки' $edit } 'The restored edit layout did not reopen the editor' | Out-Null
        Click-UI 'Ассистент'
        $questionInput = Wait-For { Find-UI 'Вопрос' $edit } 'The restored assistant draft field did not appear'
        $valuePattern = $questionInput.GetCurrentPattern([System.Windows.Automation.ValuePattern]::Pattern)
        if ($valuePattern.Current.Value -ne 'layoutcrashquestion') { throw 'The assistant draft was not restored from the layout' }
        if ((Get-FileHash -LiteralPath $layoutFile -Algorithm SHA256).Hash -ne $layoutBefore.Hash) {
            throw 'The layout file changed unexpectedly on reopen'
        }
        'PASS native crash after layout write restores tabs, mode and assistant draft'

        # 5. Full cycle: edit -> autosave -> one batched auto-commit -> forced restart -> session restore.
        Click-UI 'Ассистент'
        Edit-NoteToken 'fullcycle'
        Wait-For { [IO.File]::ReadAllText($notePath).Contains('fullcycle') } 'The full-cycle autosave did not reach the source file' | Out-Null
        $commitDeadline = (Get-Date).AddSeconds(75)
        $head = Fixture-Git $vaultPath @('rev-parse', 'HEAD')
        while ($head -eq $initialHead -and (Get-Date) -lt $commitDeadline) {
            Start-Sleep -Milliseconds 500
            $head = Fixture-Git $vaultPath @('rev-parse', 'HEAD')
        }
        if ($head -eq $initialHead) { throw 'The batched auto-commit did not arrive within the wait window' }
        if ((Fixture-Git $vaultPath @('rev-list', '--count', 'HEAD')) -ne '2') { throw 'Autosave batch produced an unexpected number of commits' }
        if (((Fixture-Git $vaultPath @('show', 'HEAD:00 Главная.md')) -join "`n") -notmatch 'fullcycle') { throw 'The batched commit did not contain the latest confirmed revision' }
        Stop-CrashProcess
        Restart-CrashAtlas
        if ((Fixture-Git $vaultPath @('rev-parse', 'HEAD')) -ne $head) { throw 'Restart after the full cycle created another commit' }
        if ([IO.File]::ReadAllText($notePath) -notmatch 'fullcycle') { throw 'The full-cycle edit was lost after restart' }
        Wait-For { Find-UI 'Исходник заметки' $edit } 'The edit mode did not restore after the full-cycle restart' | Out-Null
        'PASS native full cycle edit, autosave, single auto-commit, forced restart and session restore'

        [AtlasSmokeWindow]::PostMessage($mainHandle, 0x10, [IntPtr]::Zero, [IntPtr]::Zero) | Out-Null
        if (-not $atlas.WaitForExit(8000)) { throw 'Atlas did not close normally after recovery checks' }
        return
    }

    if ($EditorToolsOnly) {
        $edit = [System.Windows.Automation.ControlType]::Edit
        $text = [System.Windows.Automation.ControlType]::Text
        $button = [System.Windows.Automation.ControlType]::Button
        $menu = [System.Windows.Automation.ControlType]::MenuItem
        Click-UI '01 Editor Tools.md'
        Wait-For { Find-UI 'Java' $text } 'The reading preview did not label the Java block' | Out-Null
        Click-UI 'Живой предпросмотр'
        $editor = Wait-For { Find-UI 'Живой предпросмотр заметки' $edit } 'The table editor did not appear'
        $cellButton = Wait-For { Find-UI 'A · 3' $button } 'The first data cell was missing'
        Send-EditorKeys $cellButton @('{ENTER}')
        Wait-For {
            $input = Find-UI 'Правка ячейки 2, 1' $edit
            if ($input -and $input.Current.HasKeyboardFocus) { $input }
        } 'The cell did not receive keyboard focus' | Out-Null
        foreach ($key in @('{END}', '{BACKSPACE 5}', 'A 4', '{ENTER}')) {
            [System.Windows.Forms.SendKeys]::SendWait($key)
            Start-Sleep -Milliseconds 100
        }
        Wait-For { Find-UI 'A 4' $button } 'The cell edit did not appear in the table' | Out-Null
        Click-UI 'Действия строки 1'
        Click-UI 'Дублировать строку' $menu
        Click-UI 'Действия строки 2'
        Click-UI 'Переместить строку вниз' $menu
        Click-UI 'Действия строки 2'
        Click-UI 'Добавить строку сверху' $menu
        Click-UI 'Действия столбца 3'
        Click-UI 'Добавить столбец справа' $menu
        $cell = Wait-For { Find-UI 'Пустая ячейка 1, 4' $button } 'The new column did not appear'
        Send-EditorKeys $cell @('^z')
        Wait-For { -not (Find-UI 'Действия столбца 4' $button) } 'Undo did not remove the column' | Out-Null
        [System.Windows.Forms.SendKeys]::SendWait('^y')
        Wait-For { Find-UI 'Действия столбца 4' $button } 'Redo did not restore the column' | Out-Null
        if ([IO.File]::ReadAllText($toolsNote) -cne $toolsFixture) { throw 'Table editing changed the note before saving' }
        $editor = Wait-For { Find-UI 'Живой предпросмотр заметки' $edit } 'The table editor was missing after redo'
        Send-EditorKeys $editor @('^{HOME}')
        Click-UI 'Вход'
        Wait-For {
            $input = Find-UI 'Правка ячейки 1, 1' $edit
            if ($input -and $input.Current.HasKeyboardFocus) { $input }
        } 'The header cell did not receive keyboard focus' | Out-Null
        foreach ($key in @('{END}', '{BACKSPACE 4}', 'Entry', '^s')) {
            [System.Windows.Forms.SendKeys]::SendWait($key)
            Start-Sleep -Milliseconds 100
        }
        $expectedTable = @(
            '| Entry | Только проверка ID | Сравнение полных снимков по версии |  |', '| --- | --- | --- | --- |',
            '| A 4 | Принять 3 | Создать строку версии 3 |  |', '|  |  |  |  |',
            '| B · 5 | Принять 5 | Обновить до 5 |  |', '| A 4 | Принять 3 | Создать строку версии 3 |  |',
            '| C · 4 | Принять 4 | Оставить 5 |  |'
        ) -join "`n"
        $originalTable = ($toolsFixture -split "`n" | Where-Object { $_.StartsWith('|') }) -join "`n"
        $expected = $toolsFixture.Replace($originalTable, $expectedTable)
        Start-Sleep -Milliseconds 500
        if ([IO.File]::ReadAllText($toolsNote) -cne $expected) {
            if (-not [AtlasSmokeWindow]::SaveShortcut($mainHandle)) { throw 'Atlas is not the foreground window for Ctrl+S' }
        }
        Wait-For { [IO.File]::ReadAllText($toolsNote) -ceq $expected } 'The native cell save did not preserve the expected Markdown' | Out-Null
        Click-UI 'Чтение'
        Wait-For { Find-UI 'Python' $text } 'The second language did not appear in reading mode' | Out-Null
        Click-UI 'Закрыть 01 Editor Tools.md'
        Click-UI '01 Editor Tools.md'
        Wait-For { Find-UI 'Entry' ([System.Windows.Automation.ControlType]::DataItem) } 'The saved table could not be opened again' | Out-Null
        'PASS native code labels, table edits, context commands, undo/redo, and Wails Markdown save'
        Click-UI 'Закрыть базу'
        Wait-For { Find-UI 'Папка не выбрана' $text } 'Closing the editor fixture did not finish' | Out-Null
        [AtlasSmokeWindow]::PostMessage($mainHandle, 0x10, [IntPtr]::Zero, [IntPtr]::Zero) | Out-Null
        if (-not $atlas.WaitForExit(8000)) { throw 'Atlas did not close normally' }
        return
    }

    if ($FileOperationsOnly) {
        $text = [System.Windows.Automation.ControlType]::Text
        $button = [System.Windows.Automation.ControlType]::Button
        $edit = [System.Windows.Automation.ControlType]::Edit
        $radio = [System.Windows.Automation.ControlType]::RadioButton
        $menuItem = [System.Windows.Automation.ControlType]::MenuItem
        $linkNote = Join-Path $vaultPath '01 Ссылка.md'
        $targetNote = Join-Path $vaultPath '02 Цель.md'
        $renamedNote = Join-Path $vaultPath '03 Итог.md'
        $moveNote = Join-Path $vaultPath '03 Перенос.md'
        $movedNote = Join-Path $vaultPath 'Операции/03 Перенос.md'
        $folderPath = Join-Path $vaultPath 'Операции'
        $linkOriginal = "[[02 Цель]]`n[md](02%20Цель.md)`n"
        $linkRenamed = "[[03 Итог]]`n[md](03%20Итог.md)`n"

        Wait-For { Find-UI 'Индекс готов' $text } 'The local index did not finish' | Out-Null

        # Cancelled rename must not touch disk and must return focus to the tree.
        Wait-For { Find-UI '02 Цель.md' $button } 'The rename target row did not appear' | Out-Null
        Invoke-TreeKey { Find-UI '02 Цель.md' $button } { [System.Windows.Forms.SendKeys]::SendWait('{F2}') } { Find-UI 'Переименование' $text } 'The rename dialog did not open'
        [System.Windows.Forms.SendKeys]::SendWait('{ESC}')
        Wait-For { -not (Find-UI 'Переименование' $text) } 'The rename dialog did not cancel' | Out-Null
        Wait-For {
            $fresh = Find-UI '02 Цель.md' $button
            if ($fresh -and $fresh.Current.HasKeyboardFocus) { $fresh }
        } 'Focus did not return to the tree after cancellation' | Out-Null
        if ([IO.File]::ReadAllText($linkNote) -cne $linkOriginal) { throw 'Cancelled rename changed the source note' }
        if (-not (Test-Path -LiteralPath $targetNote)) { throw 'Cancelled rename removed the target' }
        'PASS native rename dialog cancellation keeps disk and returns focus'

        # Rename with incoming Markdown and wiki link rewrite.
        Invoke-TreeKey { Find-UI '02 Цель.md' $button } { [System.Windows.Forms.SendKeys]::SendWait('{F2}') } { Find-UI 'Переименование' $text } 'The rename dialog did not reopen'
        Set-UIValue 'Новое имя' '03 Итог.md'
        Click-UI 'Переименовать'
        Wait-For { Test-Path -LiteralPath $renamedNote } 'The renamed file did not appear' | Out-Null
        Wait-For { [IO.File]::ReadAllText($linkNote) -ceq $linkRenamed } 'Incoming links were not rewritten on disk' | Out-Null
        Wait-For { Find-UI 'Ссылки обновлены: 1.' $text } 'The link report notice did not appear' | Out-Null
        if (Test-Path -LiteralPath $targetNote) { throw 'The old file name survived the rename' }
        'PASS native rename with incoming Markdown and wiki link rewrite'

        # Move a file with a clean open tab into another folder.
        Click-UI 'Операции'
        Wait-For { Find-UI 'Вложенная.md' $button } 'The destination folder did not load' | Out-Null
        Click-UI '03 Перенос.md'
        Wait-For { Find-UI '03 Перенос.md' $text } 'The move fixture did not open' | Out-Null
        Wait-For { Find-UI '03 Перенос.md' $button } 'The move source row did not appear' | Out-Null
        Invoke-TreeKey { Find-UI '03 Перенос.md' $button } { [void][AtlasSmokeWindow]::ContextMenuKey($mainHandle) } {
            $first = Find-UI 'Переименовать F2' $menuItem
            if ($first -and $first.Current.HasKeyboardFocus) { $first }
        } 'The context menu did not receive keyboard focus'
        [System.Windows.Forms.SendKeys]::SendWait('{DOWN}')
        [System.Windows.Forms.SendKeys]::SendWait('{ENTER}')
        Wait-For { Find-UI 'Целевая папка' $text } 'The move dialog did not open' | Out-Null
        Click-UI 'Операции' $radio
        Click-UI 'Переместить'
        Wait-For { Test-Path -LiteralPath $movedNote } 'The moved file did not appear in the destination' | Out-Null
        Wait-For { Find-UI 'Операции/03 Перенос.md' $text } 'The open tab did not follow the moved file' | Out-Null
        if (Test-Path -LiteralPath $moveNote) { throw 'The source file survived the move' }
        'PASS native move keeps the clean open tab attached to the file'

        # Recursive folder delete with composition preview and confirmation.
        $composition = {
            $condition = New-Object System.Windows.Automation.PropertyCondition([System.Windows.Automation.AutomationElement]::NameProperty, 'Всего объектов: 3')
            $window.FindFirst([System.Windows.Automation.TreeScope]::Descendants, $condition)
        }
        Invoke-TreeKey { Find-UI 'Операции' $button } { [System.Windows.Forms.SendKeys]::SendWait('{DELETE}') } $composition 'The delete preview did not show the folder composition'
        Click-UI 'Удалить безвозвратно'
        Wait-For { -not (Test-Path -LiteralPath $folderPath) } 'The folder was not removed from disk' | Out-Null
        Wait-For { -not (Find-UI 'Операции' $button) } 'The deleted folder remained in the tree' | Out-Null
        'PASS native recursive folder delete with composition preview'

        # Refuse deletion while the file buffer is unsaved.
        Click-UI '01 Ссылка.md'
        Click-UI 'Правка'
        $editor = Wait-For { Find-UI 'Исходник заметки' $edit } 'The source editor did not appear'
        Send-EditorKeys $editor @('^{END}', 'несохранённый текст')
        $saved = [IO.File]::ReadAllText($linkNote)
        Invoke-TreeKey { Find-UI '01 Ссылка.md' $button } { [System.Windows.Forms.SendKeys]::SendWait('{DELETE}') } { Find-UI 'Несохранённые правки мешают удалению. Сохраните или отмените их в файлах:' $text } 'The busy refusal did not appear'
        $confirm = Find-UI 'Удалить безвозвратно' $button
        if ($confirm.Current.IsEnabled) { throw 'Delete confirmation stayed enabled for a dirty file' }
        Click-UI 'Отмена'
        if ([IO.File]::ReadAllText($linkNote) -cne $saved) { throw 'The refused delete changed the file' }
        'PASS native delete refusal with an unsaved buffer'

        Click-UI 'Закрыть базу'
        Click-UI 'Отбросить выбранные'
        Wait-For { Find-UI 'Папка не выбрана' $text } 'Closing the file operations fixture failed' | Out-Null
        [AtlasSmokeWindow]::PostMessage($mainHandle, 0x10, [IntPtr]::Zero, [IntPtr]::Zero) | Out-Null
        if (-not $atlas.WaitForExit(8000)) { throw 'Atlas did not close normally' }
        return
    }

    if ($MermaidOnly) {
        $image = [System.Windows.Automation.ControlType]::Image
        $edit = [System.Windows.Automation.ControlType]::Edit
        Click-UI '01 Mermaid.md'
        Click-UI 'Живой предпросмотр'
        $editor = Wait-For { Find-UI 'Живой предпросмотр заметки' $edit } 'The Mermaid editor did not appear'
        Send-EditorKeys $editor @('^{END}')
        Wait-For { Find-UI 'Mermaid' $image } 'The native sequence diagram did not render' | Out-Null
        Click-UI 'Править Mermaid'
        Wait-For { (Read-EditorText $editor).Contains('participant A as Учёт') } 'The Mermaid source did not open' | Out-Null
        if (-not [AtlasSmokeWindow]::Focus($mainHandle)) { throw 'The Mermaid editor could not receive input' }
        # Navigate from the document start with ordinary editor commands.
        # Do not reset focus between keystrokes via UI Automation.
        foreach ($key in @('^{HOME}', '{DOWN}', '{DOWN}', '{DOWN}', '{DOWN}', '{END}', '{BACKSPACE 4}', 'Orders')) {
            [System.Windows.Forms.SendKeys]::SendWait($key)
            Start-Sleep -Milliseconds 100
        }
        Wait-For { (Read-EditorText $editor).Contains('participant A as Orders') } 'The Mermaid participant was not edited' | Out-Null
        Send-EditorKeys $editor @('^{END}')
        Wait-For { Find-UI 'Mermaid' $image } 'The edited diagram did not render' | Out-Null
        if ([IO.File]::ReadAllText($mermaidNote) -cne $mermaidFixture) { throw 'Preview changed the note on disk' }
        Click-UI 'Сохранить'
        $expected = $mermaidFixture.Replace('participant A as Учёт', 'participant A as Orders')
        Wait-For { [IO.File]::ReadAllText($mermaidNote) -ceq $expected } 'Mermaid save did not preserve the Markdown source' | Out-Null
        'PASS native Mermaid sequence diagram, source edit, updated rendering and Markdown save'
        return
    }

    if ($LivePreviewOnly) {
        $edit = [System.Windows.Automation.ControlType]::Edit
        $text = [System.Windows.Automation.ControlType]::Text
        $liveLabel = 'Живой предпросмотр заметки'
        Click-UI '01 Live Preview.md'
        Wait-For { Find-UI '01 Live Preview.md' $text } 'The live preview fixture did not open' | Out-Null
        Click-UI 'Живой предпросмотр'
        $editor = Wait-For { Find-UI $liveLabel $edit } 'The live editor did not appear'
        Send-EditorKeys $editor @('^{END}')
        Wait-For {
            $propertiesButton = Find-UI 'Править YAML' ([System.Windows.Automation.ControlType]::Button)
            if ($propertiesButton) { $propertiesButton } else { Send-EditorKeys $editor @('^{END}') }
        } 'YAML properties did not appear' | Out-Null
        foreach ($label in 'Очередь необработанных сообщений', 'Каталог', 'Задача', 'DLQ, Очередь') {
            Wait-For { (Read-EditorText $editor).Contains($label) -or (Find-UI $label $text) } "Live preview text missing: $label" | Out-Null
        }
        Click-UI 'Править YAML'
        Wait-For { (Read-EditorText $editor).Contains('kind: pattern') } 'The YAML command did not reveal the source' | Out-Null
        Send-EditorKeys $editor @('^{END}', 'Atlas native live preview')
        Click-UI 'Сохранить'
        Wait-For { [IO.File]::ReadAllText($liveNote).Contains("Конец.`r`nAtlas native live preview") } 'The live editor did not save its text' | Out-Null
        $bytes = [IO.File]::ReadAllBytes($liveNote)
        if ([BitConverter]::ToString($bytes, 0, 3) -ne 'EF-BB-BF' -or [Text.Encoding]::UTF8.GetString($bytes) -match '(?<!\r)\n') {
            throw 'The live editor changed the BOM or CRLF convention'
        }
        Wait-For { Find-UI 'Сохранено' $text } 'The live editor did not acknowledge the save' | Out-Null
        'PASS native live formatting, keyboard navigation and Wails save preserving BOM and CRLF'

        Click-UI 'Закрыть базу'
        Wait-For { Find-UI 'Папка не выбрана' $text } 'Closing the live preview workspace did not finish' | Out-Null
        Click-UI 'vault'
        Wait-For { Find-UI $liveLabel $edit } 'The layout did not restore live preview' | Out-Null
        Click-UI '02 Broken YAML.md'
        Wait-For { Find-UI '02 Broken YAML.md' $text } 'The malformed YAML fixture did not open' | Out-Null
        Click-UI 'Живой предпросмотр'
        Wait-For { Find-UI 'Ошибка или неподдерживаемая конструкция в заголовке YAML.' $text } 'The YAML error was missing' | Out-Null
        'PASS native layout restore and malformed YAML'

        foreach ($size in @(8KB, 5MB)) {
            Click-UI "Size $size.md"
            Wait-For { Find-UI "Size $size.md" $text } 'The size fixture did not open' | Out-Null
            foreach ($mode in @(@('Правка', 'Исходник заметки'), @('Живой предпросмотр', $liveLabel))) {
                Click-UI $mode[0]
                $editor = Wait-For { Find-UI $mode[1] $edit } 'The test editor did not appear'
                Send-EditorKeys $editor @('^{HOME}')
                $watch = [Diagnostics.Stopwatch]::StartNew()
                [System.Windows.Forms.SendKeys]::SendWait('^{END}')
                [System.Windows.Forms.SendKeys]::SendWait('atlas-latency')
                Wait-For { (Read-EditorText $editor).Contains('atlas-latency') } 'Scrolling and editing the size fixture failed' | Out-Null
                $watch.Stop()
                [System.Windows.Forms.SendKeys]::SendWait('^z')
                Wait-For { -not (Read-EditorText $editor).Contains('atlas-latency') } 'Undo failed in the size fixture' | Out-Null
                "PASS native $($mode[0]), fixture near $size bytes, scroll and edit $($watch.ElapsedMilliseconds) ms"
            }
        }
        Click-UI 'Закрыть базу'
        Click-UI 'Отбросить выбранные'
        Wait-For { Find-UI 'Папка не выбрана' $text } 'Closing the live preview fixture failed' | Out-Null
        [AtlasSmokeWindow]::PostMessage($mainHandle, 0x10, [IntPtr]::Zero, [IntPtr]::Zero) | Out-Null
        if (-not $atlas.WaitForExit(8000)) { throw 'Atlas did not close normally' }
        return
    }

    if ($lifecycle -and !$VisualOnly) {
        $firstId = $opened[0].vaultId
        if ($firstId -notmatch '^[0-9a-f-]{36}$') { throw 'Invalid temporary profile identifier' }
        if ($CleanInstaller) { Assert-AtlasSearch 'event_id' 'Финансовый календарь.*строка 13' }
        Click-UI 'Закрыть базу'
        Wait-For { Find-UI 'Папка не выбрана' ([System.Windows.Automation.ControlType]::Text) } 'Closing the previous test profile did not finish' | Out-Null
        [AtlasSmokeWindow]::PostMessage($mainHandle, 0x10, [IntPtr]::Zero, [IntPtr]::Zero) | Out-Null
        if (-not $atlas.WaitForExit(8000)) { throw 'The first test instance did not close normally' }
        Copy-Item -LiteralPath (Resolve-Path -LiteralPath 'tests/fixtures/training').Path -Destination $secondPath -Recurse
        [IO.File]::AppendAllText((Join-Path $secondPath '00 Главная.md'), "`nдругой-профиль-999`n", [Text.UTF8Encoding]::new($false))
        $secondBefore = Read-TreeHashes $secondPath
        $running = Start-AtlasTest $AtlasExe $secondPath
        $atlas = $running.Process
        $mainHandle = $running.Handle
        $window = $running.UI
        Click-UI 'Выбрать папку'
        $picker = Wait-Dialog
        $okay = [AtlasSmokeWindow]::Child($picker, 'Button', 1)
        [AtlasSmokeWindow]::PostMessage($okay, 0xf5, [IntPtr]::Zero, [IntPtr]::Zero) | Out-Null
        Wait-For { Find-UI 'Решение о периоде' ([System.Windows.Automation.ControlType]::Button) } 'The second synthetic profile did not open' | Out-Null
        $profiles = (Get-Content -Raw -Encoding utf8 -LiteralPath $catalogue | ConvertFrom-Json).profiles
        $selected = $profiles | Where-Object path -EQ $secondPath
        if ($profiles.Count -ne 2 -or $selected.vaultId -notmatch '^[0-9a-f-]{36}$') { throw 'Second synthetic profile was not registered' }
        $secondId = $selected.vaultId
        foreach ($id in $firstId, $secondId) {
            foreach ($provider in 'local', 'router') {
                $target = "Atlas/$id/$provider"
                [AtlasSmokeCredential]::Put($target)
                $testCredentials += $target
            }
        }
        $data = Join-Path $profilePath 'Atlas/vaults'
        $services = Join-Path $data $secondId
        Click-UI 'Правка'
        $editor = Wait-For { Find-UI 'Исходник заметки' ([System.Windows.Automation.ControlType]::Edit) } 'The second editor did not appear'
        if (-not [AtlasSmokeWindow]::Focus($mainHandle)) { throw 'Cannot focus the synthetic editor' }
        $editor.SetFocus()
        [System.Windows.Forms.SendKeys]::SendWait('^{END}')
        [System.Windows.Forms.SendKeys]::SendWait('upgrade draft')
        Wait-For {
            @(Get-ChildItem -LiteralPath (Join-Path $services 'drafts') -Filter '*.json' -ErrorAction SilentlyContinue).Count -gt 0
        } 'The synthetic draft did not reach local recovery' | Out-Null
        $draftHashes = Read-TreeHashes (Join-Path $services 'drafts')
        if ($atlas.Path -ne $AtlasExe -or $atlas.HasExited) { throw 'Unexpected test process before simulated crash' }
        Stop-Process -Id $atlas.Id -Force
        if (-not $atlas.WaitForExit(8000)) { throw 'Synthetic process did not stop' }
        $settings = Join-Path $services 'config.json'
        [IO.File]::WriteAllText($settings, '{"schemaVersion":1,"assistant":{"mode":"LOCAL_ONLY","baseUrl":"http://127.0.0.1:8082/v1","model":"upgrade-fixture","contextTokens":4096,"outputTokens":512}}')
        $settingsHash = (Get-FileHash -LiteralPath $settings).Hash

        $newApp = if ($upgrade) { Install-AtlasTest $UpgradeInstaller $testInstall } else { $installedApp }
        Assert-AtlasPackageIcons $(if ($upgrade) { $UpgradeInstaller } else { $CleanInstaller }) $newApp.FullName $testUninstaller $shortcut
        if ((Compare-Object $draftHashes (Read-TreeHashes (Join-Path $services 'drafts'))) -or
            (Compare-Object $before (Read-TreeHashes $vaultPath)) -or (Compare-Object $secondBefore (Read-TreeHashes $secondPath)) -or
            $settingsHash -ne (Get-FileHash -LiteralPath $settings).Hash) {
            throw 'The installer scenario changed synthetic sources or drafts'
        }
        foreach ($credential in $testCredentials) {
            if (-not [AtlasSmokeCredential]::Exists($credential)) {
                throw 'A synthetic profile credential is missing before reopening'
            }
        }
        $running = Start-AtlasTest $newApp.FullName $secondPath
        $atlas = $running.Process
        $mainHandle = $running.Handle
        $window = $running.UI
        Click-UI 'second'
        Assert-AtlasSearch 'другой-профиль-999' '00 Главная.*строка'
        Click-UI 'Закрыть базу'
        Wait-For { Find-UI 'Папка не выбрана' ([System.Windows.Automation.ControlType]::Text) } 'Closing the second profile did not finish' | Out-Null
        $secondServiceBefore = Read-TreeHashes $services
        Click-UI 'Забыть базу vault'
        Click-UI 'Удалить данные профиля'
        Wait-For {
            $rest = (Get-Content -Raw -Encoding utf8 -LiteralPath $catalogue | ConvertFrom-Json).profiles
            $rest.Count -eq 1 -and $rest[0].vaultId -eq $secondId
        } 'The first profile did not disappear from the catalogue' | Out-Null
        if (Test-Path -LiteralPath (Join-Path $data $firstId)) { throw 'The first profile data survived cleanup' }
        if (Compare-Object $secondServiceBefore (Read-TreeHashes $services)) { throw 'Cleanup changed the remaining service directory' }
        foreach ($credential in $testCredentials) {
            $exists = [AtlasSmokeCredential]::Exists($credential)
            $expected = $credential.StartsWith("Atlas/$secondId/")
            if ($exists -ne $expected) {
                throw "Profile credential isolation failed for $($credential.Split('/')[-1]); expected presence $expected"
            }
        }
        [AtlasSmokeWindow]::PostMessage($mainHandle, 0x10, [IntPtr]::Zero, [IntPtr]::Zero) | Out-Null
        if (-not $atlas.WaitForExit(8000)) { throw 'Updated Atlas did not close normally' }
        $unrelated = Join-Path $testInstall 'keep-user-document.txt'
        [IO.File]::WriteAllText($unrelated, 'keep')
        $uninstall = Start-Process -FilePath $testUninstaller -ArgumentList '/S' -WindowStyle Hidden -PassThru
        if (-not $uninstall.WaitForExit(60000) -or $uninstall.ExitCode -ne 0) { throw 'Uninstall failed' }
        Wait-For {
            !(Test-Path -LiteralPath $newApp.FullName) -and !(Test-Path -LiteralPath $registration)
        } 'Uninstall left files or installer registration' | Out-Null
        if (!(Test-Path -LiteralPath $unrelated)) { throw 'Uninstall removed the unrelated file next to the executable' }
        if (Compare-Object $before (Read-TreeHashes $vaultPath)) { throw 'The first vault changed during the release test' }
        if (Compare-Object $secondBefore (Read-TreeHashes $secondPath)) { throw 'The second vault changed during the release test' }
        if (Compare-Object $draftHashes (Read-TreeHashes (Join-Path $services 'drafts'))) { throw 'The remaining profile draft changed' }
        if ($settingsHash -ne (Get-FileHash -LiteralPath $settings).Hash) { throw 'The remaining profile settings changed' }
        foreach ($provider in 'local', 'router') {
            if (-not [AtlasSmokeCredential]::Exists("Atlas/$secondId/$provider")) {
                throw 'Uninstall removed a credential of the remaining profile'
            }
        }
        if ($RequireCleanEnvironment) {
            'PASS T16 on a clean Windows profile after checking development tools and model software'
        } elseif ($upgrade) {
            'PASS packaged install, update, one-profile cleanup and uninstall with preserved original files'
        } else {
            'PASS packaged fresh install, both profile searches, one-profile cleanup and uninstall in the current environment'
        }
        return
    }

    if ($DiagnosticsOnly) {
        Wait-For { Find-UI 'Индекс готов' ([System.Windows.Automation.ControlType]::Text) } 'The local index did not finish' | Out-Null
        Click-UI 'Диагностика'
        Click-UI 'Просмотреть отчёт'
        Click-UI 'Сохранить отчёт'
        $saveDialog = Wait-For {
            $handle = [AtlasSmokeWindow]::Dialog($atlas.Id, 'Сохранить отчёт диагностики')
            if ($handle -ne [IntPtr]::Zero) { $handle }
        } 'Native diagnostics Save dialog did not appear'
        $edit = [AtlasSmokeWindow]::Child($saveDialog, 'Edit', 1001)
        if ($edit -eq [IntPtr]::Zero) { $edit = [AtlasSmokeWindow]::Child($saveDialog, 'Edit', 0) }
        if ($edit -eq [IntPtr]::Zero) { throw 'Save dialog filename field is missing' }
        $reportPath = Join-Path $root 'report.json'
        if (-not [AtlasSmokeWindow]::PutText($edit, $reportPath)) { throw 'Could not set the report destination' }
        $save = [AtlasSmokeWindow]::Child($saveDialog, 'Button', 1)
        if ($save -eq [IntPtr]::Zero) { throw 'Save button is missing' }
        [AtlasSmokeWindow]::PostMessage($save, 0xf5, [IntPtr]::Zero, [IntPtr]::Zero) | Out-Null
        Wait-For { Test-Path -LiteralPath $reportPath } 'The report was not saved to the temporary path' | Out-Null
        $content = Get-Content -Raw -Encoding utf8 -LiteralPath $reportPath
        $report = ConvertFrom-Json -InputObject $content
        if ($report.index.indexed -ne 7 -or !$report.index.lastSuccess -or $content -match '"path":' -or
            (Compare-Object $before (Read-TreeHashes $vaultPath))) {
            throw 'Unexpected report content or modified fixture'
        }
        'PASS native WebView2 diagnostics export via Windows Save dialog'
        return
    }

    if ($ForgetOnly) {
        Click-UI 'Закрыть базу'
        Click-UI 'Забыть базу vault'
        Click-UI 'Отмена'
        if (!(Test-Path -LiteralPath $catalogue)) { throw 'Cancelled profile is missing' }
        Click-UI 'Забыть базу vault'
        Click-UI 'Удалить данные профиля'
        Wait-For {
            $remaining = (Get-Content -Raw -Encoding utf8 -LiteralPath $catalogue | ConvertFrom-Json).profiles
            $remaining.Count -eq 0
        } 'Profile cleanup did not finish in WebView2' | Out-Null
        $service = Join-Path (Join-Path $profilePath 'Atlas/vaults') $opened[0].vaultId
        if ((Test-Path -LiteralPath $service) -or (Compare-Object $before (Read-TreeHashes $vaultPath))) {
            throw 'Cleanup did not isolate the selected service data'
        }
        'PASS native WebView2 profile cleanup and original file hashes'
        return
    }

    if ($AssistantOnly -or $AssistantCopyOnly) {
        if (-not ('AtlasAssistantServer' -as [type])) {
            Add-Type -TypeDefinition (Get-Content -Raw -Encoding utf8 -LiteralPath 'tests/e2e/assistant-server.cs')
        }
        $assistantServer = [AtlasAssistantServer]::new()
        $text = [System.Windows.Automation.ControlType]::Text
        $button = [System.Windows.Automation.ControlType]::Button
        Wait-For { Find-UI 'Индекс готов' $text } 'The assistant fixture was not indexed' | Out-Null
        Click-UI 'Модель не настроена'
        Click-UI 'Настройки модели'
        Set-UIValue 'Адрес llama-server' "http://127.0.0.1:$($assistantServer.Port)/v1"
        Set-UIValue 'ID модели' 'training-model'
        Click-UI 'Сохранить и проверить подключение'
        Wait-For { Find-UI 'Модели получены. Выберите или введите ID.' $text } 'The local model probe did not complete' | Out-Null
        if ($assistantServer.Requests -ne 1 -or $assistantServer.LastQuestion) { throw 'Probe included documents or sent multiple requests' }
        Click-UI 'Настройки модели'

        if ($AssistantCopyOnly) {
            $image = [System.Windows.Automation.ControlType]::Image
            $originalClipboard = [System.Windows.Forms.Clipboard]::GetDataObject()
            $clipboardChanged = $false
            try {
                Set-UIValue 'Вопрос' 'event_id таблица и диаграммы'
                Click-UI 'Задать вопрос'
                $tableCopy = Wait-For { Find-UI 'Копировать таблицу' $button } 'The table copy action did not appear'
                $diagramCondition = [Windows.Automation.PropertyCondition]::new([Windows.Automation.AutomationElement]::NameProperty, 'Копировать диаграмму')
                $diagramCopies = @(Wait-For {
                    $elements = @($window.FindAll([Windows.Automation.TreeScope]::Descendants, $diagramCondition))
                    if ($elements.Count -eq 2) { $elements }
                } 'Both diagram copy actions did not appear')
                Wait-For { Find-UI 'Схема 1' $image } 'The assistant Mermaid preview did not render' | Out-Null
                $answerCopy = Wait-For { Find-UI 'Копировать ответ' $button } 'The full answer copy action was missing'
                $blocks = @(
                    @{ Button = $tableCopy; Expected = [AtlasAssistantServer]::CopyTable; Status = 'Таблица скопирована.' },
                    @{ Button = $diagramCopies[0]; Expected = [AtlasAssistantServer]::CopyMermaid; Status = 'Диаграмма скопирована.' },
                    @{ Button = $diagramCopies[1]; Expected = [AtlasAssistantServer]::CopyPlantUML; Status = 'Диаграмма скопирована.' },
                    @{ Button = $answerCopy; Expected = [AtlasAssistantServer]::CopyAnswer; Status = 'Сообщение скопировано.' },
                    @{ Button = $tableCopy; Expected = [AtlasAssistantServer]::CopyTable; Status = 'Таблица скопирована.' }
                )
                foreach ($block in $blocks) {
                    $block.Button.GetCurrentPattern([System.Windows.Automation.InvokePattern]::Pattern).Invoke()
                    Wait-For { Find-UI $block.Status $text } 'The WebView2 clipboard write was not confirmed' | Out-Null
                    $clipboardChanged = $true
                    Wait-For { [System.Windows.Forms.Clipboard]::GetText().Replace("`r`n", "`n") -ceq $block.Expected } 'The clipboard did not contain the selected Markdown block' | Out-Null
                }
                if ($assistantServer.Requests -ne 2 -or (Compare-Object $before (Read-TreeHashes $vaultPath))) { throw 'Copying or unsaved editing changed the fixture or sent another request' }
                'PASS native individual Markdown copy, system clipboard, repeat, full answer copy and unchanged files'
            } finally {
                if ($clipboardChanged) {
                    try {
                        if ($originalClipboard) { [System.Windows.Forms.Clipboard]::SetDataObject($originalClipboard, $true) }
                        else { [System.Windows.Forms.Clipboard]::Clear() }
                    } catch { Write-Warning 'The original clipboard content could not be restored.' }
                }
            }
            return
        }

        Set-UIValue 'Вопрос' 'Где вычисляются экземпляры?'
        Click-UI 'Задать вопрос'
        Wait-For { Find-UI '[S1]' $button } 'S1 was not linked in WebView2' | Out-Null
        if (Find-UI '[S99]' $button) { throw 'A fabricated source became actionable' }
        if ($assistantServer.Requests -ne 2 -or $assistantServer.LastQuestion -notmatch 'вычисляет экземпляры') { throw 'The generation request did not carry its source' }
        Click-UI '[S1]'
        Wait-For { Find-UI 'Перейти к источнику' $button } 'The citation snapshot did not open' | Out-Null
        Click-UI 'Перейти к источнику'
        Wait-For { Find-UI 'Заметки/Финансовый календарь.md' $text } 'The citation did not navigate to the source file' | Out-Null
        $calendar = Join-Path $vaultPath 'Заметки/Финансовый календарь.md'
        $original = [IO.File]::ReadAllBytes($calendar)
        try {
            [IO.File]::WriteAllBytes($calendar, [byte[]](@(10) + $original))
            Click-UI '[S1]'
            Wait-For { Find-UI 'Источник изменился. Показан снимок на момент ответа.' $text } 'The citation did not preserve the old snapshot' | Out-Null
        } finally {
            [IO.File]::WriteAllBytes($calendar, $original)
        }
        'PASS T11 native local model source, unknown citation and changed snapshot'

        Set-UIValue 'Вопрос' 'Какое окно запрашивает Alerting?'
        Click-UI 'Задать вопрос'
        Wait-For { Find-UI 'Retry-After 17.' $text } 'Rate limit was not reported' | Out-Null
        Start-Sleep -Milliseconds 250
        if ($assistantServer.Requests -ne 3) { throw 'The rate-limited request was retried' }
        Set-UIValue 'Вопрос' 'pfin-events'
        Click-UI 'Задать вопрос'
        Wait-For { Find-UI 'Начало ответа.' $text } 'The incomplete stream did not reach WebView2' | Out-Null
        Click-UI 'Остановить'
        Wait-For { Find-UI 'Генерация остановлена.' $text } 'The stream did not reach its cancelled state' | Out-Null
        Wait-For { $assistantServer.Stopped -eq 1 } 'The provider did not observe cancellation' | Out-Null
        Set-UIValue 'Вопрос' 'event_id'
        Click-UI 'Задать вопрос'
        Wait-For { Find-UI 'Ответ неполный.' $text } 'The error after HTTP 200 did not keep a partial answer' | Out-Null
        Wait-For { Find-UI 'Ответ без подтверждённых ссылок.' $text } 'The answer without sources was not marked' | Out-Null
        Set-UIValue 'Вопрос' 'pfin-events'
        Click-UI 'Задать вопрос'
        Wait-For { Find-UI 'Начало ответа.' $text } 'The stream did not restart on a new question' | Out-Null
        if ($assistantServer.Requests -ne 6 -or (Compare-Object $before (Read-TreeHashes $vaultPath))) {
            throw 'Unexpected request count or source write after assistant use'
        }
        Click-UI 'Закрыть базу'
        Wait-For { Find-UI 'Папка не выбрана' $text } 'Closing did not return to the start screen' | Out-Null
        Wait-For { $assistantServer.Stopped -eq 2 } 'Closing the vault did not cancel its provider request' | Out-Null
        [AtlasSmokeWindow]::PostMessage($mainHandle, 0x10, [IntPtr]::Zero, [IntPtr]::Zero) | Out-Null
        if (-not $atlas.WaitForExit(8000)) { throw 'Atlas did not close normally' }
        'PASS T12 native SSE, rate limit, stop, request count and source hashes'
        return
    }

    if ($GitOnly) {
        if ($Width -gt 0 -and $Height -gt 0) {
            if (-not [AtlasSmokeWindow]::Resize($mainHandle, $Width, $Height)) { throw 'Could not resize the Git test window' }
            "Atlas Git window test at ${Width}x${Height}, DPI $([AtlasSmokeWindow]::GetDpiForWindow($mainHandle))"
        }
        $text = [System.Windows.Automation.ControlType]::Text
        $button = [System.Windows.Automation.ControlType]::Button
        $utf8 = [Text.UTF8Encoding]::new($false)
        Click-UI 'Git'
        Click-UI 'Создать репозиторий'
        if (Test-Path -LiteralPath (Join-Path $vaultPath '.git')) { throw 'Git initialized before confirmation' }
        Click-UI 'Подтвердить создание'
        Wait-For { Find-UI 'Нет первого коммита' $text } 'The Git branch did not appear' | Out-Null
        Fixture-Git $vaultPath @('config', '--local', 'user.name', 'Atlas Native Smoke')
        Fixture-Git $vaultPath @('config', '--local', 'user.email', 'atlas@example.invalid')
        Fixture-Git $vaultPath @('config', '--local', 'commit.gpgsign', 'false')
        Fixture-Git $vaultPath @('config', '--local', 'core.autocrlf', 'false')
        Fixture-Git $vaultPath @('config', '--local', 'core.hooksPath', (Join-Path $vaultPath '.git/atlas-test-hooks'))
        [IO.File]::WriteAllText((Join-Path $vaultPath '-choice [1].md'), "selected file`n", $utf8)
        [IO.File]::WriteAllText((Join-Path $vaultPath 'extra [2].md'), "unselected file`n", $utf8)
        Click-UI 'Обновить статус'
        Click-UI 'Сравнить Вложения/Контур.svg'
        Wait-For { Find-UI 'Вложения/Контур.svg' ([System.Windows.Automation.ControlType]::Image) } 'The Git image comparison did not render the SVG' | Out-Null
        $choice = Wait-For { Find-UI '? · -choice [1].md' ([System.Windows.Automation.ControlType]::CheckBox) } 'The Git change checkbox did not appear'
        $choice.GetCurrentPattern([System.Windows.Automation.TogglePattern]::Pattern).Toggle()
        Set-UIValue 'Сообщение коммита' 'Native selected commit'
        Click-UI 'Подготовить коммит'
        Click-UI 'Подтвердить коммит'
        Wait-For {
            $candidate = Find-UI 'История репозитория' $button
            if ($candidate -and $candidate.Current.IsEnabled) { $candidate }
        } 'Git did not return to the repository view' | Out-Null
        $committedFiles = @(Fixture-Git $vaultPath @('ls-tree', '--name-only', 'HEAD'))
        if ($committedFiles.Count -ne 1 -or $committedFiles[0] -ne '-choice [1].md') { throw 'The commit tree did not match the reviewed selection' }
        'PASS native T09 explicit initialization and selective commit from WebView2'

        New-Item -ItemType Directory -Path $barePath, $secondPath | Out-Null
        Fixture-Git $barePath @('init', '--bare', '--initial-branch=main') | Out-Null
        Fixture-Git $vaultPath @('add', '--all')
        Fixture-Git $vaultPath @('commit', '-m', 'Remaining synthetic fixture') | Out-Null
        Fixture-Git $vaultPath @('remote', 'add', 'origin', $barePath)
        Fixture-Git $vaultPath @('push', '-q', '-u', 'origin', 'main')
        Fixture-Git $secondPath @('clone', '-q', '--config', 'core.autocrlf=false', '--', $barePath, '.')
        Fixture-Git $secondPath @('config', '--local', 'user.name', 'Atlas Native Smoke')
        Fixture-Git $secondPath @('config', '--local', 'user.email', 'atlas@example.invalid')
        Fixture-Git $secondPath @('config', '--local', 'commit.gpgsign', 'false')
        Fixture-Git $secondPath @('config', '--local', 'core.autocrlf', 'false')
        Fixture-Git $secondPath @('config', '--local', 'core.hooksPath', (Join-Path $secondPath '.git/atlas-test-hooks'))
        [IO.File]::AppendAllText((Join-Path $secondPath '00 Главная.md'), "`n`natlasnativepulltoken`n", $utf8)
        Fixture-Git $secondPath @('commit', '-am', 'Native pull fixture') | Out-Null
        Fixture-Git $secondPath @('push', '-q', 'origin', 'main')
        Click-UI 'Настроить синхронизацию'
        Click-UI 'Разрешить синхронизацию'
        Click-UI 'Pull'
        Click-UI 'Подтвердить синхронизацию'
        Wait-For { Find-UI 'Синхронизация завершена.' $text } 'The fast-forward pull was not confirmed' | Out-Null
        $expectedHead = Fixture-Git $secondPath @('rev-parse', 'HEAD')
        if ((Fixture-Git $vaultPath @('rev-parse', 'HEAD')) -ne $expectedHead) { throw 'Pull did not reach the other copy HEAD' }
        Click-UI 'Закрыть Git'
        Wait-For { Find-UI 'atlasnativepulltoken' $text } 'The opened note was not refreshed after pull' | Out-Null
        Click-UI 'Поиск'
        Set-UIValue 'Запрос поиска' 'atlasnativepulltoken'
        Wait-For {
            $buttons = $window.FindAll([System.Windows.Automation.TreeScope]::Descendants,
                (New-Object System.Windows.Automation.PropertyCondition([System.Windows.Automation.AutomationElement]::ControlTypeProperty, $button)))
            $buttons | Where-Object { $_.Current.Name -match '00 Главная' -and $_.Current.Name -match 'строка' } | Select-Object -First 1
        } 'The index did not return the pulled text' | Out-Null
        'PASS native T10 fast-forward pull, open note refresh and SQLite search'

        Click-UI 'Закрыть поиск'
        Click-UI 'Git'
        [IO.File]::WriteAllText((Join-Path $vaultPath '-choice [1].md'), "локальная версия native`n", $utf8)
        Fixture-Git $vaultPath @('commit', '-am', 'Native local conflict') | Out-Null
        [IO.File]::WriteAllText((Join-Path $secondPath '-choice [1].md'), "удалённая версия native`n", $utf8)
        Fixture-Git $secondPath @('commit', '-am', 'Native remote conflict') | Out-Null
        Fixture-Git $secondPath @('push', '-q', 'origin', 'main')
        Click-UI 'Fetch'
        Click-UI 'Подтвердить синхронизацию'
        Wait-For { Find-UI 'Ветки разошлись' $text } 'Fetch did not report divergence' | Out-Null
        Click-UI 'Разрешить расхождение'
        Wait-For { Find-UI 'Файлов: 1 · Конфликтов: 1 · Не решено: 1' $text } 'Merge review did not show the unresolved conflict' | Out-Null
        Click-UI 'Удалённо' ([System.Windows.Automation.ControlType]::RadioButton)
        Wait-For { Find-UI 'Файлов: 1 · Конфликтов: 1 · Не решено: 0' $text } 'Merge choice did not resolve the conflict' | Out-Null
        Click-UI 'Проверить и подтвердить слияние'
        Click-UI 'Подтвердить локальное слияние'
        Wait-For { Find-UI 'Восстановить копию -choice [1].md' $button } 'The saved merge copy did not appear' | Out-Null
        $mergedText = [IO.File]::ReadAllText((Join-Path $vaultPath '-choice [1].md'), $utf8)
        if ($mergedText -notmatch 'удалённая версия native') { throw 'Merge result did not keep the chosen remote version' }
        $mergeParents = @((Fixture-Git $vaultPath @('show', '-s', '--format=%P', 'HEAD')) -split '\s+')
        if ($mergeParents.Count -lt 2) { throw 'Confirmed merge did not create a two-parent commit' }
        Click-UI 'Восстановить копию -choice [1].md'
        $restoredCopy = Wait-For {
            Get-ChildItem -LiteralPath $vaultPath -Filter '-choice*' -File | Where-Object { $_.Name -match 'версия' } | Select-Object -First 1
        } 'The restored merge copy file did not appear'
        if ([IO.File]::ReadAllText($restoredCopy.FullName, $utf8) -notmatch 'локальная версия native') {
            throw 'Restored merge copy did not contain the displaced local bytes'
        }
        Click-UI 'Push'
        Click-UI 'Подтвердить синхронизацию'
        Wait-For { Find-UI 'Отправка подтверждена. Для повторной проверки выполните Fetch.' $text } 'The merge push was not confirmed' | Out-Null
        $mergedHead = Fixture-Git $vaultPath @('rev-parse', 'HEAD')
        if ($mergedHead -ne (Fixture-Git $barePath @('rev-parse', 'refs/heads/main'))) { throw 'Push did not deliver the merge commit' }
        Fixture-Git $secondPath @('fetch', '-q', 'origin')
        Fixture-Git $secondPath @('merge', '--ff-only', 'origin/main') | Out-Null
        if ((Fixture-Git $secondPath @('rev-parse', 'HEAD')) -ne $mergedHead) { throw 'The second copy did not receive the merge commit' }
        if ([IO.File]::ReadAllText((Join-Path $secondPath '-choice [1].md'), $utf8) -notmatch 'удалённая версия native') {
            throw 'The second copy did not receive the merged text'
        }
        'PASS native T11 divergence merge, saved copy restore and repeated push'

        [AtlasSmokeWindow]::PostMessage($mainHandle, 0x10, [IntPtr]::Zero, [IntPtr]::Zero) | Out-Null
        if (-not $atlas.WaitForExit(8000)) { throw 'Atlas did not close normally' }
        return
    }

    if ($VisualOnly) {
        $image = [System.Windows.Automation.ControlType]::Image
        $text = [System.Windows.Automation.ControlType]::Text
        Wait-For { Find-UI 'Контур календаря' $image } 'Embedded rasterized SVG did not appear' | Out-Null
        Click-UI 'Большой.svg'
        Wait-For { Find-UI 'Превышен допустимый размер или лимит предпросмотра.' $text } 'Oversized SVG was not rejected' | Out-Null
        Click-UI 'Схемы'
        Click-UI 'Поток.mmd'
        Wait-For { Find-UI 'Схемы/Поток.mmd' $image } 'Standalone Mermaid did not render without Java' | Out-Null
        Click-UI 'Запрос.puml'
        $renderStarted = [Diagnostics.Stopwatch]::StartNew()
        Wait-For { Find-UI 'Схемы/Запрос.puml' $image } 'Bundled PlantUML did not render' | Out-Null
        "Bundled PlantUML first render: $($renderStarted.ElapsedMilliseconds) ms"
        Click-UI 'Рендереры'
        Wait-For { Find-UI 'Проверить инструменты' ([System.Windows.Automation.ControlType]::Button) } 'Renderer settings did not open' | Out-Null
        Wait-For { Find-UI 'Встроенный комплект' ([System.Windows.Automation.ControlType]::RadioButton) } 'Bundled renderer was not offered' | Out-Null
        Click-UI 'Закрыть'
        'PASS native SVG, Mermaid, bundled PlantUML and local settings entry'

        if ($Java) {
          $profile = Join-Path (Join-Path $profilePath 'Atlas/vaults') $opened[0].vaultId
          $config = @{
            schemaVersion = 1
            renderers = @{
                java = (Resolve-Path -LiteralPath $Java).Path
                jar = (Resolve-Path -LiteralPath $PlantUML).Path
                jarHash = (Get-FileHash -LiteralPath $PlantUML -Algorithm SHA256).Hash.ToLowerInvariant()
                jarVersion = $PlantUMLVersion
            }
        } | ConvertTo-Json -Depth 4
          [IO.File]::WriteAllText((Join-Path $profile 'config.json'), $config, $utf8)
          Click-UI 'Рендереры'
          Click-UI 'Проверить инструменты'
          Wait-For { Find-UI "PlantUML $PlantUMLVersion проверен." $text } 'PlantUML could not be verified in the renderer settings' | Out-Null
          Click-UI 'Закрыть'
        }
        Click-UI '01 Встроенные.md'
        Wait-For { Find-UI 'Схема 1' $image } 'Embedded Mermaid did not render' | Out-Null
        Wait-For { Find-UI 'Схема 2' $image } 'Embedded PlantUML did not render' | Out-Null
        Wait-For { Find-UI 'Схемы/Поток.mmd' $image } 'Wiki diagram attachment did not render' | Out-Null
        Wait-For { Find-UI 'Схемы/Запрос.puml' $image } 'Wiki PlantUML attachment did not render' | Out-Null
        Click-UI 'Живой предпросмотр'
        Wait-For { Find-UI 'PlantUML' $image } 'PlantUML live widget did not render' | Out-Null
        Click-UI 'Править PlantUML'
        Wait-For { Find-UI 'Живой предпросмотр заметки' ([System.Windows.Automation.ControlType]::Edit) } 'PlantUML source is not editable' | Out-Null
        Click-UI 'Запрос.puml'
        Wait-For { Find-UI 'Схемы/Запрос.puml' $image } 'Standalone PlantUML did not render' | Out-Null
        Click-UI '02 Ошибка.md'
        Wait-For { Find-UI 'Строка 8' ([System.Windows.Automation.ControlType]::Button) } 'Syntax error did not point to source line 8' | Out-Null
        Click-UI 'Строка 8'
        Wait-For { Find-UI 'Исходник заметки' ([System.Windows.Automation.ControlType]::Edit) } 'Syntax error did not open source' | Out-Null
        Click-UI 'Требует Graphviz.puml'
        if ($Java) {
            Wait-For { Find-UI 'Для этой схемы требуется Graphviz. Проверьте путь к dot.exe в настройках.' $text } 'Missing external Graphviz was not reported' | Out-Null
        } else {
            Wait-For { Find-UI 'Требует Graphviz.puml' $image } 'Bundled DOT did not render' | Out-Null
            Click-UI 'Классы.plantuml'
            Wait-For { Find-UI 'Классы.plantuml' $image } 'Bundled class diagram did not render' | Out-Null
        }
        if ($network.Pending()) { throw 'The preview made an unexpected network connection' }
        if (Compare-Object $before (Read-TreeHashes $vaultPath)) { throw 'A4 preview changed the synthetic fixture' }
        'PASS T08 separate and embedded diagrams, wiki attachment, source diagnostics, network and source hashes'
        Click-UI '01 Встроенные.md'
        Click-UI 'Живой предпросмотр'
        $edit = [System.Windows.Automation.ControlType]::Edit
        $editor = Wait-For { Find-UI 'Живой предпросмотр заметки' $edit } 'Live editor did not appear'
        Send-EditorKeys $editor @('^{END}')
        Wait-For { Find-UI 'PlantUML' $image } 'Live PlantUML did not appear'
        Click-UI 'Править PlantUML'
        Wait-For { (Read-EditorText $editor).Contains('Alice -> Bob: Пример') } 'PlantUML source did not open' | Out-Null
        if (-not [AtlasSmokeWindow]::Focus($mainHandle)) { throw 'The PlantUML editor could not receive input' }
        foreach ($key in @('{END}', ' updated')) {
            [System.Windows.Forms.SendKeys]::SendWait($key)
            Start-Sleep -Milliseconds 150
        }
        Wait-For { (Read-EditorText $editor).Contains('Alice -> Bob: Пример updated') } 'PlantUML source was not edited' | Out-Null
        Send-EditorKeys $editor @('^{END}')
        Wait-For { Find-UI 'PlantUML' $image } 'Edited PlantUML did not render' | Out-Null
        $embeddedFile = Join-Path $vaultPath '01 Встроенные.md'
        if ([IO.File]::ReadAllText($embeddedFile) -cne $fixture) { throw 'Live rendering wrote the note' }
        Click-UI 'Сохранить'
        $expected = $fixture.Replace('Alice -> Bob: Пример', 'Alice -> Bob: Пример updated')
        Wait-For { [IO.File]::ReadAllText($embeddedFile) -ceq $expected } 'PlantUML save did not preserve the Markdown source' | Out-Null
        'PASS native PlantUML live editing, rendering unsaved input and explicit save'
        Click-UI 'Закрыть базу'
        Wait-For { Find-UI 'Папка не выбрана' $text } 'Closing A4 vault failed' | Out-Null
        [AtlasSmokeWindow]::PostMessage($mainHandle, 0x10, [IntPtr]::Zero, [IntPtr]::Zero) | Out-Null
        if (-not $atlas.WaitForExit(8000)) { throw 'Atlas did not close normally' }
        return
    }

    if (-not $SearchOnly) {
        Click-UI 'Правка'
        $source = Wait-For { Find-UI 'Исходник заметки' ([System.Windows.Automation.ControlType]::Edit) } 'CodeMirror did not appear'
        $note = Join-Path $vaultPath '00 Главная.md'
        if ([AtlasSmokeWindow]::Focus($mainHandle)) {
            $source.SetFocus()
            if ([AtlasSmokeWindow]::GetForegroundWindow() -ne $mainHandle) { throw 'Atlas is not the foreground window' }
            [System.Windows.Forms.SendKeys]::SendWait('^{END}')
            [System.Windows.Forms.SendKeys]::SendWait('Atlas native smoke')
        } else {
            $valuePattern = $null
            if (-not $source.TryGetCurrentPattern([System.Windows.Automation.ValuePattern]::Pattern, [ref]$valuePattern) -or $valuePattern.Current.IsReadOnly) {
                throw 'The CodeMirror input is unavailable through UI Automation'
            }
            $valuePattern.SetValue((Get-Content -Raw -Encoding utf8 -LiteralPath $note) + 'Atlas native smoke')
        }
        Click-UI 'Сохранить'
        Wait-For { (Get-Content -Raw -Encoding utf8 -LiteralPath $note).Contains('Atlas native smoke') } 'CodeMirror save did not reach NTFS' | Out-Null
        'PASS native CodeMirror -> Wails -> Go -> NTFS save'
    }

    Wait-For { Find-UI 'Индекс готов' ([System.Windows.Automation.ControlType]::Text) } 'The local index did not finish' | Out-Null
    Click-UI 'Поиск'
    $query = Wait-For { Find-UI 'Запрос поиска' ([System.Windows.Automation.ControlType]::Edit) } 'The search input did not appear'
    $queryValue = $null
    if ($query.TryGetCurrentPattern([System.Windows.Automation.ValuePattern]::Pattern, [ref]$queryValue)) {
        $queryValue.SetValue('event_id')
    } else {
        if (-not [AtlasSmokeWindow]::Focus($mainHandle)) { throw 'Atlas is not the foreground window' }
        $query.SetFocus()
        if ([AtlasSmokeWindow]::GetForegroundWindow() -ne $mainHandle) { throw 'Atlas is not the foreground window' }
        [System.Windows.Forms.SendKeys]::SendWait('event_id')
    }
    $result = Wait-For {
        $buttons = $window.FindAll([System.Windows.Automation.TreeScope]::Descendants,
            (New-Object System.Windows.Automation.PropertyCondition([System.Windows.Automation.AutomationElement]::ControlTypeProperty,
                [System.Windows.Automation.ControlType]::Button)))
        $buttons | Where-Object { $_.Current.Name -match 'Финансовый календарь' -and $_.Current.Name -match 'строка 13' } | Select-Object -First 1
    } 'The index did not return the expected fixture and source line'
    $result.GetCurrentPattern([System.Windows.Automation.InvokePattern]::Pattern).Invoke()
    Wait-For { Find-UI 'Заметки/Финансовый календарь.md' ([System.Windows.Automation.ControlType]::Text) } 'Opening the indexed source failed' | Out-Null
    'PASS native SQLite search and opening indexed Markdown'

    Click-UI 'Закрыть базу'
    Wait-For { Find-UI 'Папка не выбрана' ([System.Windows.Automation.ControlType]::Text) } 'Closing the vault did not return to the start screen' | Out-Null
    [AtlasSmokeWindow]::PostMessage($mainHandle, 0x10, [IntPtr]::Zero, [IntPtr]::Zero) | Out-Null
    if (-not $atlas.WaitForExit(8000)) { throw 'Atlas did not close normally' }
} finally {
    if ($network) { $network.Stop() }
    $env:LOCALAPPDATA = $originalLocal
    $env:PATH = $originalPath
    if ($atlas -and -not $atlas.HasExited) {
        Stop-Process -Id $atlas.Id
        [void]$atlas.WaitForExit(8000)
    }
    if ($assistantServer) { $assistantServer.Dispose() }
    foreach ($credential in $testCredentials) { [AtlasSmokeCredential]::Remove($credential) }
    if ($testUninstaller -and (Test-Path -LiteralPath $testUninstaller)) {
        $registration = Get-ItemProperty -LiteralPath 'HKCU:/Software/Microsoft/Windows/CurrentVersion/Uninstall/AtlasDesktop' -ErrorAction SilentlyContinue
        if ($registration.InstallLocation -eq (Split-Path -Parent $testUninstaller)) {
            $uninstall = Start-Process -FilePath $testUninstaller -ArgumentList '/S' -WindowStyle Hidden -PassThru
            [void]$uninstall.WaitForExit(60000)
        }
    }
    if (Test-Path -LiteralPath $root) {
        $target = (Resolve-Path -LiteralPath $root).Path
        $expectedParent = [System.IO.Path]::GetFullPath([System.IO.Path]::GetTempPath()).TrimEnd('\')
        if ((Split-Path -Parent $target).Equals($expectedParent, [System.StringComparison]::OrdinalIgnoreCase) -and
            (Split-Path -Leaf $target) -match '^atlas-smoke-[0-9a-f]{32}$') {
            Remove-Item -LiteralPath $target -Recurse -Force -ErrorAction SilentlyContinue
        }
    }
}
