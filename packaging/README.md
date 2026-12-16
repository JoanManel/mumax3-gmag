# MuMax-server GMAG v0.1.0-rc2

Release candidate. The official MuMax3 engine and NVIDIA driver are required
separately; neither is modified or bundled.

## Build or install

Build from the RC2 source checkpoint with Go (`CGO_ENABLED=0`):
`go test ./cmd/mumax3-server`, then
`go build -trimpath -o mumax3-server-gmag ./cmd/mumax3-server`.
On Windows set `$env:CGO_ENABLED = '0'` and output
`mumax3-server-gmag.exe`. To cross-compile from Linux set
`GOOS=windows GOARCH=amd64 CGO_ENABLED=0`.

Packaged archives contain the binary, license, checksum manifest, install and
uninstall scripts, example configuration and test jobs. Verify the archive
SHA256 against the independently obtained expected value. Checksum values
detect changes but are not a digital signature.

- Windows (PowerShell): `Get-FileHash .\package.zip -Algorithm SHA256`,
  then extract and run `.\install.ps1 -Destination 'C:\path\to\mumax3'`.
- Linux: `sha256sum -c package.tar.gz.sha256`, then extract and run
  `bash install.sh /path/to/mumax3`.

Use the existing installation directory if desired. Neither installer
replaces the official server, changes PATH, starts services, or copies jobs.
An existing GMAG executable is not overwritten. Use the corresponding
uninstall script after stopping the GMAG service safely.

## Isolated smoke test

Stop the official server on the test host only after ensuring that accepted
jobs (including remote executions of local jobs) have completed and no new
admissions are possible. Use a separate working directory and a free port.
Copy the bundled `server-test` directory into it. Never copy test jobs
directly into production. Obtain GPU UUIDs using:

```sh
nvidia-smi --query-gpu=uuid,name --format=csv
```

From the test working directory start the installed server using:

```sh
/path/to/mumax3-server-gmag -gpu-mode=standalone -gpu-uuids=GPU-REPLACE-WITH-FULL-UUID -exec=/path/to/mumax3 -l=127.0.0.1:35460 -scan=127.0.0.1 -ports=35460
```

On Windows use the actual `mumax3.exe` path and `mumax3-server-gmag.exe`.
Use a host firewall or isolated network to prevent other nodes reaching the
test port; the listen flag alone does not restrict every interface.
Open http://127.0.0.1:35460 and enable a selected GPU. Explicit UUID mode starts
disabled. Check successful outputs and drain before stopping the test.

Managed mode requires `-gpu-mode=managed`, explicit UUIDs and a private
`GMAG_GPU_CONTROL_TOKEN` environment variable of at least 32 characters without
whitespace. Never put the token in Git, a command line or a public config file.
Use the authenticated loopback API and validate the external adapter separately.
`config.example.json` is a reference for CLI settings only; the executable
does not parse it. Do not run competing servers against the same queues or GPUs.

For source checkouts see [service deployment](../docs/service-deployment.md)
and [security limitations](../SECURITY.md). Packaged archives do not install
services automatically. The candidate must be validated on the deployment hardware.
