# Per-attempt simulation GUI — T2a/T2b

Opt-in `"SimulationGUI": true` in worker JSON (pilot helper
`--simulation-gui`). Disabled by default; no change to the original engine
source, default headless launch, external coordination wire or existing
protected publication. The GUI launch policy changes the effective managed
enrollment fingerprint when enabled; use a new separately agreed managed
enrollment, not an edit of an existing managed worker. Both standalone and
managed may display and open an accepted simulation GUI. The latter remains
read-only for allocation.

The unchanged engine receives `-http=127.0.0.1:0`. Upstream GoServe listens on
that address and publishes the *actual* port using httpfs.Put(OD()+"gui").
The local attempt proxy consumes only the exact case-sensitive
<job>.out/gui put, bounded to 64 bytes, and never forwards or persists it
as scientific output. Malformed/conflicting reports do not establish a
link or fail a successful computation. The reported address must be a
canonical nonzero IPv4 loopback endpoint. No port scan or lookup from old
results. This is evidence from the trusted engine, not a verified
process-owner observation. A missing report means no link; it does not
mean a job is absent.

A separate ephemeral loopback gateway attaches to the exact operation,
job and GPU token. Running jobs shows Open simulation GUI after receiving
the report. The gateway URL uses an operation-specific path; the upstream
GUI uses document.URL for POST updates and PUT events, while GET plot/render
resources are absolute paths. The gateway rewrites only the operation
path to /, enforces exact Host/Origin for events, same-origin plot/render
referer, body limits, no redirects and no browser credential forwarding.
No cookies, no persistent admin token, no arbitrary browser-selected
proxy address. The gateway is revoked at launcher exit (or on any earlier failure),
before waiting for remaining descendants, terminal publication and logical drain. The operation path rejects
a stale URL even if a future gateway reuses the port. A report is not a
continuous liveness or process-identity proof: engine startup/exit races
and unexpected local port reuse are possible; do not treat it as authority.
The native engine listener is itself local and uses the original trusted
GUI semantics, not an authenticated sandbox.

The GUI can run arbitrary native MuMax commands and alter scientific
results; use only with trusted users and scripts. It is separate from GPU
authorization. Deny/disable does not close or stop the GUI or the job;
operator-initiated engine break/pause is the original GUI behavior, not a
new server process-kill action. No claim of forced termination or successful
result publication after arbitrary user commands. Existing containment,
terminal evidence and uncertainty rules remain.

## Remote GUI (T2b)

Optional, separate TLS listener on each worker. The worker's native GUI,
administration and coordination endpoints stay on literal loopback. A
private worker JSON can contain the following additional fields (example
documentation-only IPs and paths; replace them with actual approved values):

```json
{
  "SimulationGUI": true,
  "SimulationGUIRemote": {
    "Listen": "192.0.2.10:35500",
    "Clients": "192.0.2.20/32,192.0.2.21/32",
    "Certificate": "/private/worker-gui.pem",
    "Key": "/private/worker-gui-key.pem"
  }
}
```

Use absolute host-specific paths, a current TLS certificate with the exact
listener IP in its subject alternative names, a private key protected by
the OS, and a dedicated port distinct from local administration and
coordination (not 443). TLS 1.3 only. Install the lab CA in the trusted
client's browser/OS; do not bypass certificate checks. Limit firewall access
to the explicitly approved client addresses. Loopback-only test fixtures
are not evidence of LAN/firewall acceptance. No automatic firewall or
certificate installation. A bind error rejects startup; a later listener
failure leaves accepted work untouched. Disabled unless explicitly configured.

The protected origin JSON may contain:

```json
{
  "SimulationGUIWorkers": "worker-a=192.0.2.10:35500,worker-b=192.0.2.11:35500"
}
```

The identities must be exact configured worker credential names at that
origin. This is a private operator mapping, not autodiscovery; no network
probe or remote server credentials are involved. The job dashboard shows
"Open simulation GUI (if ready)" only for an active retained grant with
an explicit mapping. A grant is not proof of process liveness or GUI
readiness. The target worker resolves the operation ID against its
ephemeral active registry; absent, finished, or stale operations return
404. Native update/event/plot requests go to that same operation. No
admin, coordination, generic proxy or result file endpoints are exposed.
An existing GUI remains available while its job drains. Refresh the
origin history for changed grants.

Direct client CIDR and exact Host checks are enforced at the TLS listener;
no proxy forwarding headers or user passwords. POST/PUT require the
same Origin and operation URL; native plot/render GETs require the
operation-specific same-origin referer. Browser credentials are stripped
before forwarding. A remote GUI origin is shared by the trusted jobs on
one worker; it is not an isolation boundary for mutually hostile scripts.
The native engine's address report is trusted, not independently verified
against OS socket ownership. Use only in the trusted lab with trusted
engine, scripts, local processes and clients; do not expose to the
Internet or an untrusted multi-user network. Accidental or hostile
local port reuse/report spoofing is not fully ruled out. No browser
certificate authority or firewall changes are performed by the server.

The enabled remote listener policy and frozen certificate chain are bound
to the managed effective fingerprint. Configure at new enrollment, including
certificate changes; no edit of an existing managed authority. The external
GPUadmin wire protocol and receipts remain unchanged. The local worker
UI still links to its local gateway. Remote users use the origin link.

Tests: synthetic mock reports actual loopback GUI; actual hosted controlled
worker must show link, proxy GET, preserve it during deny, complete
publication, remove link/gateway after drain and omit gui metadata from
published output. Unit tests cover exact token, invalid reports, stale
operation, origin and credential isolation. Browser DOM checks ensure the
link is displayed in both modes but no managed allocation controls. Real
installed engine GUI and user interruption still require physical testing.
T2b candidate tests add trusted-client scope, exact operation routing,
remote same-origin events, stale link revocation, actual TLS hosted
standalone/managed service fixtures, and browser origin link rendering.
No physical LAN, real CUDA, or installed-engine GUI acceptance claimed.
