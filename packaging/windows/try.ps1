# Checks the packages in dist/ on Windows: install, open, close, uninstall.
$ErrorActionPreference = 'Stop'
function Shot($name) {
  Add-Type -AssemblyName System.Windows.Forms, System.Drawing
  $b = [Windows.Forms.SystemInformation]::VirtualScreen
  $i = New-Object Drawing.Bitmap $b.Width, $b.Height
  [Drawing.Graphics]::FromImage($i).CopyFromScreen($b.Location, [Drawing.Point]::Empty, $b.Size)
  $i.Save("$PWD\$name.png")
}
Copy-Item testdata\contract.pdf $HOME
$srv = Start-Process python '-m http.server 8123 --bind 127.0.0.1' -WorkingDirectory dist -PassThru -WindowStyle Hidden
Start-Sleep 3
$env:QUIRE_URL = 'http://127.0.0.1:8123'
Get-Content dist\install.ps1 -Raw | Invoke-Expression
Stop-Process $srv
$exe = "$env:LOCALAPPDATA\Programs\Quire\quire.exe"
if (-not (Test-Path "$env:APPDATA\Microsoft\Windows\Start Menu\Programs\Quire.lnk")) { throw 'no Start menu entry' }
$p = Start-Process $exe "`"$HOME\contract.pdf`"" -PassThru
$set = "$env:LOCALAPPDATA\Quire\Data\settings.json"
$ok = $false
foreach ($i in 1..60) { # a recent file proves the page ran in the window
  if ((Test-Path $set) -and (Select-String -Quiet 'contract.pdf' $set)) { $ok = $true; break }
  Start-Sleep 1
}
Start-Sleep 5
Shot 'windows'
$m = New-Object IO.MemoryStream # a small copy in the log, for a quick look
[Drawing.Image]::FromFile("$PWD\windows.png").Save($m, [Drawing.Imaging.ImageFormat]::Jpeg)
"PICTURE $([Convert]::ToBase64String($m.ToArray()))"
$pic = [Drawing.Bitmap]::FromFile("$PWD\windows.png") # a blank window has hardly any colours
$seen = @{}
for ($x = 60; $x -lt $pic.Width - 60; $x += 7) { for ($y = 60; $y -lt $pic.Height - 90; $y += 7) { $c = $pic.GetPixel($x, $y); if ($c.R -gt 240 -and $c.G -gt 200 -and $c.G -lt 230 -and $c.B -lt 110) { $seen['yellow']++ }; if ($c.R -lt 20 -and $c.G -gt 50 -and $c.G -lt 70 -and $c.B -lt 55) { $seen['green']++ } } }
"yellow $($seen['yellow']) green $($seen['green'])"
if (-not $seen['yellow'] -or -not $seen['green']) { throw 'the window is blank' }
$p.Refresh()
"window: '$($p.MainWindowTitle)' exited: $($p.HasExited)"
if (-not $ok) { throw 'the document did not open' }
if (-not (Test-Path "$env:LOCALAPPDATA\Quire\Cache\webview")) { throw 'not using the native window' }
Get-Content $set
# F11 presents over the whole screen and Esc goes back to the same window.
Add-Type 'using System; using System.Runtime.InteropServices; public static class Win { [StructLayout(LayoutKind.Sequential)] public struct R { public int L, T, Rt, B; } [DllImport("user32.dll")] public static extern bool GetWindowRect(IntPtr h, out R r); [DllImport("user32.dll")] public static extern bool SetForegroundWindow(IntPtr h); }'
function Where-Window { $r = New-Object Win+R; [void][Win]::GetWindowRect($p.MainWindowHandle, [ref]$r); "$($r.L) $($r.T) $($r.Rt) $($r.B)" }
$before = Where-Window
[void][Win]::SetForegroundWindow($p.MainWindowHandle)
(New-Object -ComObject WScript.Shell).AppActivate($p.Id) | Out-Null
Start-Sleep 1
[Windows.Forms.SendKeys]::SendWait('{F11}')
Start-Sleep 4
$during = Where-Window
Shot 'present'
$m = New-Object IO.MemoryStream
[Drawing.Image]::FromFile("$PWD\present.png").Save($m, [Drawing.Imaging.ImageFormat]::Jpeg)
"PRESENT $([Convert]::ToBase64String($m.ToArray()))"
[Windows.Forms.SendKeys]::SendWait('{ESC}')
Start-Sleep 3
$after = Where-Window
"window $before, presenting $during, after $after"
$b = [Windows.Forms.Screen]::PrimaryScreen.Bounds
if ($during -ne "0 0 $($b.Width) $($b.Height)") { throw 'presenting did not fill the screen' }
if ($after -ne $before) { throw 'the window did not come back' }
[void]$p.CloseMainWindow()
if (-not $p.WaitForExit(15000)) { Shot 'failed'; throw 'did not close' }
Start-Process "$env:LOCALAPPDATA\Programs\Quire\uninstall.exe" '/S' -Wait
Start-Sleep 4
if (Test-Path $exe) { throw 'still installed' }
'all good'
