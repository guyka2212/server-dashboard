# Downloads ServerDash and starts it, now and whenever Windows starts.
# Run it in a terminal opened with "Run as administrator". Options are passed on.
$ErrorActionPreference = 'Stop'
$ProgressPreference = 'SilentlyContinue'
[Net.ServicePointManager]::SecurityProtocol = [Net.SecurityProtocolType]::Tls12
$url = 'https://github.com/guyka2212/server-dashboard/releases/latest/download'
if ($env:SERVERDASH_URL) { $url = $env:SERVERDASH_URL }
$arch = if ($env:PROCESSOR_ARCHITECTURE -eq 'ARM64') { 'arm64' } else { 'amd64' }
$file = "serverdash-windows-$arch.exe"
$dir = Join-Path $env:TEMP ([Guid]::NewGuid())
New-Item -ItemType Directory $dir | Out-Null
try {
    Write-Host 'Downloading ServerDash...'
    Invoke-WebRequest -UseBasicParsing "$url/$file" -OutFile "$dir\$file"
    Invoke-WebRequest -UseBasicParsing "$url/SHA256SUMS" -OutFile "$dir\SHA256SUMS"
    $line = Get-Content "$dir\SHA256SUMS" | Where-Object { $_.EndsWith(" $file") }
    if (-not $line -or $line.Split(' ')[0] -ne (Get-FileHash "$dir\$file" -Algorithm SHA256).Hash) {
        throw 'The download is damaged. Try again.'
    }
    & "$dir\$file" start @args
    if ($LASTEXITCODE -ne 0) { throw 'The installation failed.' }
} finally {
    Remove-Item -Recurse -Force $dir
}
