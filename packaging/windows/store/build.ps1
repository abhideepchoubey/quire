# Builds dist\Quire-Store.msix, the package for the Microsoft Store, from the
# tested quire.exe in dist\quire-windows-x64.zip. It is left unsigned: the Store
# signs it. identity.json holds the names from Partner Center, Product identity.
$ErrorActionPreference = 'Stop'
$here = $PSScriptRoot
$kit = Get-ChildItem "${env:ProgramFiles(x86)}\Windows Kits\10\bin\10.*\x64\makeappx.exe" | Sort-Object { [version]$_.Directory.Parent.Name } | Select-Object -Last 1
if (-not $kit) { throw 'the Windows SDK is missing' }
$id = Get-Content "$here\identity.json" -Raw | ConvertFrom-Json
$version = (Get-Content VERSION -Raw).Trim()
$dir = Join-Path ([IO.Path]::GetTempPath()) ([guid]::NewGuid())
Expand-Archive dist\quire-windows-x64.zip $dir
$app = "$dir\Quire"
Copy-Item "$here\images" "$app\Images" -Recurse
$x = Get-Content "$here\AppxManifest.xml" -Raw
foreach ($p in @{ NAME = $id.name; PUBLISHER = $id.publisher; PUBLISHERNAME = $id.publisherName; DISPLAY = $id.displayName; VERSION = $version }.GetEnumerator()) {
  $x = $x.Replace("@$($p.Key)@", [Security.SecurityElement]::Escape($p.Value))
}
[IO.File]::WriteAllText("$app\AppxManifest.xml", $x)
# The index of icon sizes, all in the one package.
$pri = "$($kit.DirectoryName)\makepri.exe"
& $pri createconfig /cf "$dir\pri.xml" /dq en-US /o | Out-Null
$c = [xml](Get-Content "$dir\pri.xml" -Raw)
$c.SelectNodes('//packaging') | ForEach-Object { [void]$_.ParentNode.RemoveChild($_) }
$c.Save("$dir\pri.xml")
& $pri new /pr $app /cf "$dir\pri.xml" /mn "$app\AppxManifest.xml" /of "$app\resources.pri" /o
if ($LASTEXITCODE) { throw 'makepri failed' }
& $kit.FullName pack /d $app /p dist\Quire-Store.msix /o
if ($LASTEXITCODE) { throw 'makeappx failed' }
Remove-Item $dir -Recurse -Force
