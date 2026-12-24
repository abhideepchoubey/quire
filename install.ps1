# Installs Quire for the current user. No administrator needed.
#   irm https://github.com/abhideepchoubey/quire-website/releases/latest/download/install.ps1 | iex
& {
  $ErrorActionPreference = 'Stop'; $ProgressPreference = 'SilentlyContinue'
  $url = if ($env:QUIRE_URL) { $env:QUIRE_URL } else { 'https://github.com/abhideepchoubey/quire-website/releases/latest/download' }
  $dir = New-Item -ItemType Directory -Path (Join-Path ([IO.Path]::GetTempPath()) ([guid]::NewGuid()))
  try {
    [Net.ServicePointManager]::SecurityProtocol = [Net.SecurityProtocolType]::Tls12
    Write-Host 'Downloading Quire...'
    $exe = Join-Path $dir 'Quire-Setup.exe'; $sums = Join-Path $dir 'SHA256SUMS'
    Invoke-WebRequest "$url/Quire-Setup.exe" -OutFile $exe -UseBasicParsing
    Invoke-WebRequest "$url/SHA256SUMS" -OutFile $sums -UseBasicParsing
    $want = (Get-Content $sums | Where-Object { $_ -match ' Quire-Setup\.exe$' }) -split ' ' | Select-Object -First 1
    if (-not $want -or (Get-FileHash $exe -Algorithm SHA256).Hash -ne $want) { throw 'The download is damaged, nothing was installed.' }
    $p = Start-Process $exe '/S' -Wait -PassThru
    if ($p.ExitCode) { throw 'Quire could not be installed. If it is open, close it and try again.' }
    Write-Host 'Quire is installed. Open it from the Start menu.'
  } finally { Remove-Item $dir -Recurse -Force }
}
