# Per-attempt simulation GUI — T2a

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
proxy address. The gateway is closed when the contained attempt returns,
before terminal publication and logical drain. The operation path rejects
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

T2a is local only: access on the executing host, or via independently
authorized remote desktop. A worker dashboard reached through a port tunnel
does not automatically forward the per-attempt GUI port. No network-wide
bind, new firewall rule or direct LAN GUI yet. T2b must design a separate
trusted LAN access endpoint with stable routing to the exact active
operation (including TLS, explicit network scope and stale-link rejection).
Do not expose GPUadmin's loopback coordination or admin endpoint to do so.

Tests: synthetic mock reports actual loopback GUI; actual hosted controlled
worker must show link, proxy GET, preserve it during deny, complete
publication, remove link/gateway after drain and omit gui metadata from
published output. Unit tests cover exact token, invalid reports, stale
operation, origin and credential isolation. Browser DOM checks ensure the
link is displayed in both modes but no managed allocation controls. Real
installed engine GUI and user interruption still require physical testing.
