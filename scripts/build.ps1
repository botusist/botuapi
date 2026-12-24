$ErrorActionPreference = 'Stop'

New-Item -ItemType Directory -Path 'bin' -Force | Out-Null
$env:CGO_ENABLED = '0'
$env:GOOS = 'linux'
$env:GOARCH = 'amd64'
go build -trimpath -ldflags '-s -w' -o 'bin/botuapi-linux-amd64' ./cmd/botuapi
$hash = (Get-FileHash -Algorithm SHA256 -LiteralPath 'bin/botuapi-linux-amd64').Hash.ToLowerInvariant()
Set-Content -LiteralPath 'bin/botuapi-linux-amd64.sha256' -Value "$hash  botuapi-linux-amd64"
