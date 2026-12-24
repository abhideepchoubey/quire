# Runs Microsoft's own certification checks on the Store package and lists
# what they found. Run after try.ps1, which makes the signed copy.
$kit = "${env:ProgramFiles(x86)}\Windows Kits\10\App Certification Kit\appcert.exe"
if (-not (Test-Path $kit)) { 'the certification kit is not here'; exit 0 }
& $kit reset | Out-Null
& $kit test -appxpackagepath "$PWD\test.msix" -reportoutputpath "$PWD\report.xml" | Select-Object -Last 8
$r = [xml](Get-Content report.xml -Raw)
"OVERALL $($r.REPORT.OVERALL_RESULT)"
foreach ($t in $r.SelectNodes('//TEST')) {
  "$($t.RESULT.InnerText) (optional $($t.OPTIONAL)) $($t.NAME)"
  if ($t.RESULT.InnerText -ne 'PASS') { $t.SelectNodes('.//MESSAGE') | Select-Object -First 8 | ForEach-Object { "    $($_.TEXT)" } }
}
exit 0
