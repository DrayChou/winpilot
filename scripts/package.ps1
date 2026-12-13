$ErrorActionPreference = 'Stop'
Set-Location (Join-Path $PSScriptRoot '..')
$version = (bun -e "import c from './mygo.config.ts'; console.log(c.version)")
if ($LASTEXITCODE -or $version -notmatch '^\d+\.\d+\.\d+$') { throw 'Invalid MyGo version' }
if ($env:GITHUB_REF_TYPE -eq 'tag' -and $env:GITHUB_REF_NAME -cne "v$version") { throw 'Version does not match tag' }
if (!(Select-String -Path dist/index.html -SimpleMatch "WinPilot $([char]183) $version" -Quiet -Encoding UTF8)) { throw 'Rebuild the frontend first' }
$notes = (Get-Content CHANGELOG.md -Raw -Encoding UTF8) -split '(?m)^## ' | Where-Object { $_.StartsWith("$version ") }
if (!$notes) { throw 'Missing changelog entry' }
$out = Join-Path $pwd 'release'
if (Test-Path $out) { throw 'Move previous release/ out of the way first' }
$stage = New-Item -ItemType Directory -Path (Join-Path ([IO.Path]::GetTempPath()) ([guid]::NewGuid().ToString()))
try {
  New-Item -ItemType Directory -Path $out | Out-Null
  $base = "WinPilot-$version-windows-x64"
  $bin = 'build/windows-amd64'
  Copy-Item "$bin/WinPilot.exe", "$bin/icon.png", README.md, README.en.md, DEPLOY.md, GUIDE.md $stage.FullName
  New-Item -ItemType Directory -Path "$($stage.FullName)/assets" | Out-Null
  Copy-Item assets/overview.png "$($stage.FullName)/assets/overview.png"
  Copy-Item "$bin/winpilot-setup-$version-amd64.exe" "$out/$base-setup.exe"
  Compress-Archive "$($stage.FullName)/*" "$out/$base.zip"
  Get-ChildItem $out -File | ForEach-Object { (Get-FileHash $_.FullName).Hash.ToLowerInvariant() + '  ' + $_.Name } | Set-Content "$out/SHA256SUMS.txt" -Encoding ascii
  [IO.File]::WriteAllText("$out/NOTES.md", $notes.Trim(), [Text.UTF8Encoding]::new($false))
} finally { Remove-Item $stage.FullName -Recurse -Force }
