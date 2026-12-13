# Web interface requirements

Status: operator-approved layout and authority requirements, 2026-12-13. Not an implemented UI or evidence of browser acceptance. Public UI labels are English.

## Page structure

Preserve the longitudinal layout of the upstream status page (cmd/mumax3-server/status.go). The compact upper part contains node/peer monitoring, Compute service, Running jobs and a queue summary. Upper monitoring sections may use responsive columns. The bottom section is User jobs: one column, full available width, in normal page flow, with no fixed-height scrolling pane or side-by-side user cards. This section grows as users keep their historical completed simulations in their directories. Each user's jobs remain grouped by directory with collapsible sections as in the original UI. Preserve the relative job names and links to existing output directories where authorized. Do not prune, move, hide permanently or delete old work in order to make the dashboard compact.

Filters by name and state and preservation of expansion state across refreshes are proposed usability enhancements, not mandatory new backend behavior. Show running, queued, completed, failed and uncertain states based on actual evidence; the protected ledger and verified publication override legacy heuristic status. Long lists may use lazy rendering provided the complete history is accessible and no data are discarded. Keep queue/files available when all GPUs are disabled.

## Compute service authority

The controlled-worker modes share the same monitoring layout.

| Operation | Standalone | Managed |
| --- | --- | --- |
| GPU identity, admission state, activity, certainty and drain | Read | Read |
| GPU utilization, VRAM and temperature | Read, when actually available | Read, when actually available |
| Enable/disable an individual GPU | Authenticated native control | Not offered; rejected server-side |
| Drain all | Authenticated native control | Not offered; rejected server-side |
| External grant/deny state | Not applicable | Read only |

Use the existing control API with session/revision checks. Display mode from verified runtime state, never from a browser toggle. In managed mode remove allocation mutation controls rather than merely styling them as disabled. The backend manual mutation fence remains mandatory, including stale clients. No alternate permission path, automatic standalone fallback, kill or reset button. A local agent's temporary autonomy uses the same managed protocol, not the MuMax UI. Keep desired permission, activity, uncertainty and physical availability distinct; logical drain is not a physical handover certificate. If telemetry or communication evidence is unavailable, say unknown rather than invent a reading. Master connectivity is owned by GPUadmin; do not infer its status from a worker's last command.

## Data and access boundaries

The origin and worker may be separate processes of one executable. A unified presentation does not imply a shared mutable database or unrestricted origin file access. Define authenticated read-only origin queue projections, authorized result navigation and bounded pagination before exposing protected historical jobs. Do not expose private paths, credentials, staging artifacts or raw database content. Keep local worker control loopback-only unless an independently approved architecture changes that restriction. Use text-safe rendering for user-supplied paths and names. Do not make a dashboard request a new claim, change permissions or requeue a job.

## Acceptance

- Browser checks at narrow and wide viewport widths, with many users and thousands of retained completed jobs; bottom section remains a single full-width vertical column.
- Expand/collapse, result links and status refresh preserve the native grouping; no lost or fabricated state.
- Standalone enables/disables one GPU with no cancellation of accepted work; managed presents monitoring only and rejects direct manual HTTP mutation attempts.
- Stale revisions, missing telemetry, unreachable origin and recovery-required states remain visible and conservative.
- Authentication and scope checks, no secrets in URLs or browser storage, no access to protected staging or unrelated users' results.
- No regression in origin queue, worker execution or distributed publication.

## U1 — Mode-aware worker and legacy layout candidate

The local authenticated worker view has a compact responsive peer/compute area, full-width running operations and a clearly separated queue/user-history area. It is not an origin proxy; no fabricated queue, telemetry or master connectivity. Mode comes from the immutable runtime policy. Standalone allocation controls are dynamically constructed only for a valid standalone status; managed, disconnected and unknown-mode views have no allocation controls in the DOM. Existing backend mutation rejection and session/revision checks remain. ExternalAllowed is the retained per-device permission, not a live coordinator connection. LocalDrained is per-device logical drainage, not grouped or physical proof. Existing JSON fields are preserved. Legacy status retains original queue/files/actions and all user directories in full-width native details elements at the bottom, with expansion state in tab session storage (names only, no credentials). U2 must add protected-origin read-only queue projection, bounded history pagination and authorized result access; placeholders on worker are not implementation of history. U3 browser and many-user acceptance remain open. No new legacy routes or mutation semantics.

## U2a — Protected origin history candidate

The origin provides /dashboard and /dashboard.js (public shell only) and administrator-only POST /gmag/v1/dashboard-history. Existing origin administrator credential is kept in browser memory only; worker and GPUadmin credentials do not authorize this view. Exact Host/Origin checks and restrictive CSP. Separate read-only observation scans the job root without touching Users, scheduler cursor, fair-share or admission. Output directories are not traversed; include orphan .out and ledger jobs even if the script was removed. Hidden private staging is not exposed. The ledger projection contains no raw credentials, absolute paths or diagnostics. Show recorded active/uncertain/sealed/installing/completed/failed, missing output and unverified legacy output separately; queued_candidate means no reservation was seen, not admission authority. Filesystem and ledger observations are not atomic together. Live cursor pages (max 200) can change between requests; explicitly refresh. Single-flight scan, 100000 visited entries/rows and cooperative five-second budget; fail unavailable rather than silently truncate. Bounded response, not a hard filesystem memory or time guarantee. Bottom groups in full-width details, load more retains prior pages. No result file serving or cross-origin aggregation yet; U2b will address scoped authorized navigation. This is administrator-only, not a multi-user authorization system. No new coordination API fields or routes.

## U2b — Scoped result navigation candidate

The existing authenticated administrator dashboard offers per-job nested output browsing, exact name pagination and attachment downloads. New POST dashboard-results and dashboard-download accept only a job-relative identity and a result-relative path. Existing exact Host/Origin checks and administrator authorization apply; never put tokens in URLs. No generic filesystem endpoint, staging access or mutation. Completed records require matching publication metadata and no conflicting temporary install; nonterminal reservations are rejected. Unrecorded historical outputs remain explicitly unverified and browsable only under their exact job-derived final directory. No full result hash verification is implied. Hidden components, traversal, aliases and symlinks rejected (the published input provenance is the one explicitly visible hidden file for recorded completions). Exact entry spelling and os.Root confinement; trusted operator-owned filesystem, no defense against hostile privileged independent writers or arbitrary hardlink planting. Per-request listing limits, one result observation at a time, 64 MiB download cap to bound browser buffering. Larger scientific outputs remain on disk and require authorized local storage access; future scalable streaming download is separate from simulator transport. No allocation, ledger, scheduler or coordination mutation. No per-user authorization model yet; this is an administrator view.

## U3 — Browser and usability candidate

History filters apply only to loaded jobs, with an explicit match count; pagination remains accessible and nothing is deleted. Refresh returns to the first live page, preserving user expansion and current filters. Reconnect clears previous history, filters and expansion. Result response generation checks and request deadlines prevent stale responses after navigation or disconnect. A real Chromium fixture test exercises 2400 synthetic jobs, 24 users, desktop/mobile width, nested result browsing and downloads, standalone/managed controls, stale commands and unavailable status. Fixture HTTP responses are synthetic; native hosted tests independently exercise actual server authorization, publication and file scope. Browser test is not a real mixed-host, multi-user access-control or physical acceptance test. Use Python Playwright with installed Chromium: python gmag/tests/web-interface/browser.test.py. Browser evidence is recorded separately from candidate implementation.
