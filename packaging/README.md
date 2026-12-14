# MuMax-server GMAG v0.1.0-rc1

Candidate for physical GPU validation. The official MuMax3 executable and NVIDIA driver are required separately; they are not modified or bundled.

## Install
Windows (PowerShell): .\install.ps1 -Destination 'C:\path\to\mumax3'
Linux: bash install.sh /path/to/mumax3
Use the existing installation directory if desired. Neither installer replaces the official server, changes PATH, starts services, or copies jobs. An existing GMAG executable is not overwritten.
Uninstall with the corresponding uninstall script and same destination, after stopping GMAG.

## Test
Stop the official server on the test host first. Use a separate working directory and an isolated peer scan/port. Copy server-test into that directory, never directly into production. Run nvidia-smi --query-gpu=uuid,name --format=csv to identify GPUs.
From the test working directory start the installed GMAG executable with:
-gpu-mode standalone -gpu-uuids GPU-REPLACE-WITH-FULL-UUID -exec /path/to/mumax3 -l 127.0.0.1:35360 -scan 127.0.0.1 -ports 35360
On Windows use the actual mumax3.exe path. Ensure the port is free. Open http://127.0.0.1:35360 and enable the desired GPU. Explicit UUID mode starts disabled.
Managed mode requires -gpu-mode managed and a private GMAG_GPU_CONTROL_TOKEN environment variable of at least 32 characters without whitespace. Do not put the token in a config file or command line. The agent must use the authenticated loopback API. Coordinate the adapter before deployment.
config.example.json is a reference for CLI settings only; the executable does not parse it.
Do not run official and GMAG servers concurrently against the same queues, GPU or ports. No automatic service changes are made.
Physical GPU validation and joint GPUAdmin tests remain pending.
