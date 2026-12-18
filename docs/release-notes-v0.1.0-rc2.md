# MuMax-server GMAG v0.1.0-rc2

Public prerelease of a minimal extension to the upstream MuMax3 distributed
simulation server. The official simulator, numerical engine and CUDA libraries
are not replaced or included.

## Features
- Per-UUID GPU visibility and permission control, with safe logical draining
  of already admitted work.
- Standalone local browser controls and managed authenticated loopback control.
- Compact automatically refreshed monitoring, user job filters, sorting,
  normalized Windows file links and immediate local peer display.
- Read-only local-owned queue statistics.
- Windows/Linux AMD64 packages, installation scripts, documentation,
  sample simulations, source commit marker and SHA256 manifests.

## Validation
Both native standard GitHub-hosted Linux and Windows runners must pass
unit tests, compile the executable and pass install/uninstall checks before
this prerelease is created. Linux additionally runs the Go race detector.
These are software and packaging tests, not physical GPU execution tests.
Standalone and managed control have been exercised in earlier physical pilots;
complete physical multi-node and external GPU agent integration validation
remain deployment-specific and are not claimed for these binaries.

## Installation and safety
Obtain the official MuMax3 engine and a compatible NVIDIA driver separately.
Unpack the appropriate archive and verify SHA256. Read the included
documentation. Do not start a competing server on an active production job
root or GPU, and drain affected simulations before changing services.
Use trusted private networks only: the new permission API does not secure
the original distributed RPC, file service or simulation interfaces.
Do not expose these interfaces to the public Internet.

The legacy upstream scheduler and result handling are intentionally retained.
The release has no persistent GPU permission state or job priorities.
An unreachable queue is not an empty queue, and logical drain is not a
physical-release certificate. See SECURITY.md and the API documentation.
