param(
  [ValidateSet('amd64', 'arm64')] [string] $Arch = 'amd64',
  [string] $Publisher = 'CN=Loom',
  [string] $Certificate
)
$ErrorActionPreference = 'Stop'
Add-Type -AssemblyName System.Drawing
$stage = Join-Path ([IO.Path]::GetTempPath()) ([guid]::NewGuid().ToString())
$assets = New-Item -ItemType Directory -Path (Join-Path $stage 'Assets') -Force
try {
  Copy-Item bin/loom.exe $stage
  [xml] $manifest = Get-Content -Raw "$PSScriptRoot/app_manifest.xml"
  $manifest.Package.Identity.Publisher = $Publisher
  $manifest.Package.Identity.ProcessorArchitecture = if ($Arch -eq 'amd64') { 'x64' } else { 'arm64' }
  $manifest.Save((Join-Path $stage 'AppxManifest.xml'))

  $mark = [Drawing.Image]::FromFile((Resolve-Path 'build/appicon.png').Path)
  try {
    foreach ($tile in @('StoreLogo:50:50','Square150x150Logo:150:150','Square44x44Logo:44:44','Wide310x150Logo:310:150','SplashScreen:620:300')) {
      $name, $w, $h = $tile.Split(':')
      $bitmap = [Drawing.Bitmap]::new([int]$w, [int]$h)
      $canvas = [Drawing.Graphics]::FromImage($bitmap)
      try {
        $canvas.DrawImage($mark, [int](($bitmap.Width-$bitmap.Height)/2), 0, $bitmap.Height, $bitmap.Height)
        $bitmap.Save((Join-Path $assets.FullName "$name.png"), [Drawing.Imaging.ImageFormat]::Png)
      } finally {
        $canvas.Dispose()
        $bitmap.Dispose()
      }
    }
  } finally {
    $mark.Dispose()
  }

  $output = "bin/loom-$Arch.msix"
  MakeAppx.exe pack /d $stage /p $output /o
  if ($LASTEXITCODE) { throw "MakeAppx failed: $LASTEXITCODE" }
  if ($Certificate) {
    signtool.exe sign /fd SHA256 /f $Certificate $output
    if ($LASTEXITCODE) { throw "Signing failed: $LASTEXITCODE" }
  }
} finally {
  Remove-Item -LiteralPath $stage -Recurse -Force
}
