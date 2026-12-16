# MuMax GMAG 0.2.0 development packages

These are development candidates, not a final release. Each archive contains one executable:
- mumax3-server-gmag: requires the separately installed official MuMax3 engine and NVIDIA driver.
- mumax3-admin: independent monitor and optional authenticated controller, does not require CUDA.

Verify the archive SHA256 against the independently obtained expected value before extracting.
Run `bash install.sh /path/to/bin` on Linux. On Windows run
`.\install.ps1 -Destination 'C:\path\to\bin'` from the extracted directory.
The installer verifies the executable (Linux verifies all manifest files) and refuses
to overwrite an existing binary. Neither script starts services, modifies queues,
copies credentials, replaces the official engine or writes to PATH.
The uninstall script removes only that package's executable. Drain and stop existing
compute services safely before updating; keep a rollback copy of binary and service configuration.
Configuration files, certificates and simulation results are never removed by these scripts.

The server continues to use CLI arguments; its reference config is not parsed.
The administrator accepts an optional JSON config file with `-config`.
See [central-admin.md](docs/central-admin.md) for mode selection, certificates,
configuration and deployment. Use only a trusted compute network; legacy HTTP
RPC and file service are not encrypted by the new control port.
