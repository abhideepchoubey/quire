# Installs dist\Quire-Store.msix the way the Store would, with a certificate
# made here for the test, opens a document, closes it and uninstalls.
$ErrorActionPreference = 'Stop'
$id = Get-Content "$PSScriptRoot\identity.json" -Raw | ConvertFrom-Json
$cert = New-SelfSignedCertificate -Type Custom -Subject $id.publisher -KeyUsage DigitalSignature -FriendlyName test -CertStoreLocation Cert:\CurrentUser\My -TextExtension '2.5.29.37={text}1.3.6.1.5.5.7.3.3', '2.5.29.19={text}'
Export-Certificate -Cert $cert -FilePath test.cer | Out-Null
Import-Certificate -FilePath test.cer -CertStoreLocation Cert:\LocalMachine\TrustedPeople | Out-Null
Copy-Item dist\Quire-Store.msix test.msix
$sign = Get-ChildItem "${env:ProgramFiles(x86)}\Windows Kits\10\bin\10.*\x64\signtool.exe" | Select-Object -Last 1
& $sign.FullName sign /fd SHA256 /sha1 $cert.Thumbprint test.msix
if ($LASTEXITCODE) { throw 'signing failed' }
Add-AppxPackage test.msix
$pkg = Get-AppxPackage $id.name
$pkg | Format-List Name, Version, PackageFamilyName, InstallLocation, SignatureKind
Copy-Item testdata\contract.pdf $HOME
Start-Process "shell:AppsFolder\$($pkg.PackageFamilyName)!Quire" "`"$HOME\contract.pdf`""
$ok = $false
$places = "$env:LOCALAPPDATA\Packages\$($pkg.PackageFamilyName)\LocalCache\Local\Quire\Data\settings.json", "$env:LOCALAPPDATA\Quire\Data\settings.json"
foreach ($i in 1..60) {
  foreach ($s in $places) { if ((Test-Path $s) -and (Select-String -Quiet 'contract.pdf' $s)) { $ok = $true; "settings: $s" } }
  if ($ok) { break }
  Start-Sleep 1
}
Start-Sleep 6
Add-Type -AssemblyName System.Windows.Forms, System.Drawing
$b = [Windows.Forms.SystemInformation]::VirtualScreen
$i = New-Object Drawing.Bitmap $b.Width, $b.Height
[Drawing.Graphics]::FromImage($i).CopyFromScreen($b.Location, [Drawing.Point]::Empty, $b.Size)
$m = New-Object IO.MemoryStream
$i.Save($m, [Drawing.Imaging.ImageFormat]::Jpeg)
"PICTURE $([Convert]::ToBase64String($m.ToArray()))"
$p = @(Get-Process quire -ErrorAction SilentlyContinue)
$p | Format-List Id, Path, MainWindowTitle
if (-not $ok) { throw 'the document did not open' }
if ($p.Count -ne 1 -or $p[0].Path -notlike "$($pkg.InstallLocation)*") { throw 'not running from the package' }
[void]$p[0].CloseMainWindow()
if (-not $p[0].WaitForExit(15000)) { throw 'did not close' }
Remove-AppxPackage $pkg.PackageFullName
if (Get-AppxPackage $id.name) { throw 'still installed' }
'all good'
