param([string]$AtlasExe = 'build/bin/Atlas.exe', [switch]$SearchOnly)

$ErrorActionPreference = 'Stop'
Add-Type -AssemblyName UIAutomationClient
Add-Type -AssemblyName UIAutomationTypes
Add-Type -AssemblyName System.Windows.Forms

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
    [DllImport("user32.dll")] private static extern bool AttachThreadInput(uint first, uint second, bool attach);
    [DllImport("kernel32.dll")] private static extern uint GetCurrentThreadId();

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
'@

function Wait-For([scriptblock]$Probe, [string]$Message) {
    $deadline = (Get-Date).AddSeconds(12)
    while ((Get-Date) -lt $deadline) {
        $result = & $Probe
        if ($result) { return $result }
        Start-Sleep -Milliseconds 100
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

function Click-UI([string]$Name) {
    $element = Wait-For {
        $candidate = Find-UI $Name ([System.Windows.Automation.ControlType]::Button)
        if ($candidate -and $candidate.Current.IsEnabled) { $candidate }
    } "Missing or disabled button $Name"
    $pattern = $null
    if ($element.TryGetCurrentPattern([System.Windows.Automation.InvokePattern]::Pattern, [ref]$pattern)) {
        $pattern.Invoke()
    } elseif ($element.TryGetCurrentPattern([System.Windows.Automation.TogglePattern]::Pattern, [ref]$pattern)) {
        $pattern.Toggle()
    } else {
        if (-not [AtlasSmokeWindow]::Focus($mainHandle)) { throw 'Atlas is not the foreground window' }
        $element.SetFocus()
        if ([AtlasSmokeWindow]::GetForegroundWindow() -ne $mainHandle) { throw 'Atlas is not the foreground window' }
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

$root = Join-Path ([System.IO.Path]::GetTempPath()) ('atlas-smoke-' + [guid]::NewGuid().ToString('N'))
$vaultPath = Join-Path $root 'vault'
$profilePath = Join-Path $root 'local'
$atlas = $null
$originalLocal = $env:LOCALAPPDATA
try {
    New-Item -ItemType Directory -Path $root, $profilePath | Out-Null
    Copy-Item -LiteralPath (Resolve-Path -LiteralPath 'tests/fixtures/training').Path -Destination $vaultPath -Recurse
    $before = Read-TreeHashes $vaultPath
    $env:LOCALAPPDATA = $profilePath
    $atlas = Start-Process -FilePath (Resolve-Path -LiteralPath $AtlasExe).Path -WorkingDirectory $vaultPath -PassThru
    $mainHandle = Wait-For {
        $atlas.Refresh()
        if ($atlas.HasExited) { throw "Atlas exited with code $($atlas.ExitCode)" }
        if ($atlas.MainWindowHandle -ne [IntPtr]::Zero) { $atlas.MainWindowHandle }
    } 'The Atlas window did not appear'
    $window = [System.Windows.Automation.AutomationElement]::FromHandle($mainHandle)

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
    $env:LOCALAPPDATA = $originalLocal
    if ($atlas -and -not $atlas.HasExited) { Stop-Process -Id $atlas.Id }
    if (Test-Path -LiteralPath $root) {
        $target = (Resolve-Path -LiteralPath $root).Path
        $expectedParent = [System.IO.Path]::GetFullPath([System.IO.Path]::GetTempPath()).TrimEnd('\')
        if ((Split-Path -Parent $target).Equals($expectedParent, [System.StringComparison]::OrdinalIgnoreCase) -and
            (Split-Path -Leaf $target) -match '^atlas-smoke-[0-9a-f]{32}$') {
            Remove-Item -LiteralPath $target -Recurse -Force -ErrorAction SilentlyContinue
        }
    }
}
