# Trusted operator UI — T1

The original server assumes trusted peers and has no ordinary user login.
The protected origin/worker must preserve that usability without granting
recovery or external coordination authority to a browser. This policy is
explicitly configured; authenticated access remains the default in the public
fork. The physical-pilot branch remains unchanged.

## Configure

In a new private worker JSON set `"TrustedLocalBrowser": true`. The control
listener remains literal loopback; the current local browser can view status
and, only in standalone mode, enable/disable GPUs or drain all. This is
host-level trust, not identity authentication; every local client (including
processes or tunnels that appear local) may obtain the ordinary capability.
Do not enable on an untrusted multi-user host. Managed UI is monitoring only,
including when a capability or persistent administrator credential is present.
No change to the GPUadmin wire protocol or enrollment/permission policy.
The setting affects only the administrative view, not the frozen engine,
identity, coordination endpoint or authority. Keep the existing AdminToken
private for recovery and authenticated API use.

Protected origin JSON may contain `"TrustedDashboardClients": "127.0.0.1/32"`
or explicit comma-separated canonical CIDRs for approved direct browser IPs
(e.g. a documentation-only 192.0.2.10/32). Outside loopback TLS remains
mandatory; choose the smallest permitted scopes and restrict the listener
with network policy. No anonymous access to grants, file transport or worker credentials.
Optional ordinary dashboard actions are separately enabled by DashboardJobActions. Ordinary history, final output listing
and attachments use the trusted browser capability; existing file validation
and read budgets remain. No trust of X-Forwarded-For or proxies. A proxy
or tunnel may collapse client identities; do not enable behind one unless
its access boundary is independently enforced. If a browser is not in the
configured scope it sees the collapsed administrator sign-in. No password
change feature.

For a new isolated pilot root, the corresponding pilot.py flags are
--trusted-local-browser (worker) and --trusted-dashboard-clients CIDRs
(origin). Do not edit an actively running worker's configuration or convert
existing enrollment. New branch uses separate test builds; do not silently
replace the frozen physical-pilot binaries.

## Boundary and checks

Per-runtime random capability in no-store HTML for direct trusted clients;
never the persistent admin token. JavaScript sends a dedicated header only
to same-origin ordinary routes. Exact Host/Origin, POST JSON, required Origin
for capability-based mutation, non-simple custom header, fetch metadata
check, no CORS, no iframe, no cookies, no URL secrets or browser storage.
This prevents ordinary cross-site web requests, not malicious local or
allowlisted programs. Revision/session compare-and-swap and durable command
checks remain. No new control over simulation processes. Recovery routes
require the original bearer even with trusted capability. Existing bearer
API works unchanged, including admin CLI and worker transport. No login field
on trusted pages after script starts; restricted pages retain collapsed
sign-in. Tests cover disabled policy, direct IP, bad bearer, cross-site,
missing Origin, stale command, recovery rejection and actual Chromium
synthetic UI behavior. No physical or live lab validation yet.

## Remaining compatibility

T2a adds optional per-attempt local GUI; see [simulation GUI](simulation-gui.md). T2b adds explicitly configured direct trusted-LAN access through a separate TLS worker GUI listener and origin mapping; physical acceptance remains pending. No new server kill endpoint. A GUI is an arbitrary MuMax command console for trusted users, not a sandbox. Do not equate operator interruption with GPU reallocation.
T3a adds explicit ordinary queue reload and frozen-input reruns; see [job actions](job-actions.md). T3b explicit interruption and safe retirement of results remain pending. Do not expose legacy kill/rm RPCs or erase a completed/uncertain ledger to emulate them.
