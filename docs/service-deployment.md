# Deploying MuMax-server GMAG as a service

Examples for RC2. Adapt paths, service account, GPU UUIDs and network parameters.
All addresses below are examples; `192.0.2.0/24` is reserved for documentation
and must be replaced with your real trusted subnet before use.

## Before changing a running server

Record the current service configuration, working directory, binary hash and
restart policy. Keep the official executable and a backup of the service
configuration. Preserve all job directories and outputs.
Disable admissions on affected compute GPUs, prevent new submissions and
coordinate with peer nodes until *both* local executions and all running jobs
owned by the affected server have completed. Confirm results and actual
process state. A local idle flag is not proof of remote completion.
If there is any uncertainty, do not stop the service. Never force-kill running
simulations for normal maintenance.

Find the actual physical GPU UUIDs with
`nvidia-smi --query-gpu=index,name,uuid --format=csv`.
The job root contains one directory per user. Use a dedicated test root for
validation, or preserve the existing production working directory for migration.
Archive old jobs outside this root after verifying they are no longer active.

## Windows (WinSW)

Use a separately obtained trusted WinSW binary. Copy it to a private service
directory (e.g. `C:\ProgramData\MuMax-GMAG\MuMax-GMAG.exe`).
Create an XML file with the same base name alongside it. Edit this standalone
example before installing:

```xml
<service>
  <id>MuMax-GMAG</id>
  <name>MuMax-server GMAG</name>
  <description>Distributed micromagnetic simulation server</description>
  <executable>C:\MuMax3\mumax3-server-gmag.exe</executable>
  <arguments>-exec="C:\MuMax3\mumax3.exe" -l=192.0.2.10:35360 -scan=192.0.2.1-254 -ports=35360 -gpu-mode=standalone -gpu-uuids=GPU-REPLACE-WITH-FULL-UUID</arguments>
  <workingdirectory>C:\MuMaxJobs</workingdirectory>
  <startmode>Automatic</startmode>
  <delayedAutoStart>true</delayedAutoStart>
  <onfailure action="restart" delay="10 sec"/>
  <log mode="roll"/>
</service>
```

Create the working directory beforehand; configure the intended service
identity with the minimum file and GPU permissions required. Protect the
service directory and XML from non-administrator writes. Test the actual
account's access to CUDA and the job root. Do not store secrets in the XML.

After safely stopping the original service, use an elevated PowerShell from
the WinSW directory:

```powershell
.\MuMax-GMAG.exe install
Start-Service MuMax-GMAG
Get-Service MuMax-GMAG
Invoke-RestMethod http://127.0.0.1:35360/gpu-control/status
Invoke-RestMethod http://127.0.0.1:35360/queue/status
```

For an existing WinSW installation reuse its actual service name and XML,
rather than installing a competing service. Rollback: drain, stop the GMAG
service, restore original XML/launch configuration and start only the original
instance, checking job roots and outputs.

## Linux (systemd)

Create the intended unprivileged user and job root. Example unit
`/etc/systemd/system/mumax-gmag.service` (adapt paths and identity):

```ini
[Unit]
Description=MuMax-server GMAG
Wants=network-online.target
After=network-online.target

[Service]
Type=simple
User=mumax
Group=mumax
WorkingDirectory=/srv/mumax/jobs
ExecStart=/opt/mumax3/mumax3-server-gmag -exec=/opt/mumax3/mumax3 -l=192.0.2.10:35360 -scan=192.0.2.1-254 -ports=35360 -gpu-mode=standalone -gpu-uuids=GPU-REPLACE-WITH-FULL-UUID
Restart=on-failure
RestartSec=10

[Install]
WantedBy=multi-user.target
```

If the existing engine requires a library path, configure its verified
`LD_LIBRARY_PATH` in the unit. Do not inherit a stale restrictive
`CUDA_VISIBLE_DEVICES` setting. After the original instance is safely stopped:

```sh
sudo systemctl daemon-reload
sudo systemctl enable --now mumax-gmag
systemctl status mumax-gmag
journalctl -u mumax-gmag -n 50 --no-pager
curl -fsS http://127.0.0.1:35360/gpu-control/status
curl -fsS http://127.0.0.1:35360/queue/status
```

## Firewall and verification

Restrict TCP 35360 and any needed simulation GUI ports (35367 + slot index)
to the trusted peer/client network and expected executables where supported.
For example, on Windows configure inbound rules for server TCP 35360 and,
for two GPU slots, simulator TCP 35367–35368, scoped to the real trusted subnet.
Linux can restrict the same ports with its existing firewall policy.
Review existing broad rules and other interfaces; the server may bind additional
interfaces regardless of the advertised address. Do not expose legacy RPC,
file or debug interfaces to the Internet.

On startup the server indexes its job root before serving HTTP; large historic
queues may delay readiness. Check service logs and the API—not just the
service manager status. Verify local and remote discovery, test a simulation,
then check its outputs at the origin. Explicit UUID permissions reset to
disabled on restart. Enable only GPUs that are not allocated elsewhere.

## Managed mode

Change `-gpu-mode=managed` only after a coordinated maintenance window and
validation of the external agent. Supply the private
`GMAG_GPU_CONTROL_TOKEN` through a protected service environment,
never the command line or committed configuration. The mode cannot change at
runtime. The managed permission endpoint is authenticated and loopback-only;
the original RPC and file endpoints retain upstream security semantics.
See the [authorization contract](../gmag/docs/minimal-extension.md).
