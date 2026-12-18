# Changelog

## v0.2.0

- Rebased on upstream master of 8 December 2026, retaining upstream benchmarks and documentation.
- Independent central monitor with optional mutually authenticated remote GPU control.
- Persistent reservations, conservative recovery, terminal cancellation and explicit Redo.
- Rounded GPU-seconds display (accounting unchanged), neutral server title.
- Windows and Linux AMD64 packages for server and administrator.

Software and packaging validation does not certify physical GPU behavior or a hardened deployment.

## v0.1.0-rc2 (release candidate)

- Compact status layout, periodic browser refresh and per-user filtering/sorting.
- Local node appears immediately in peer list; Windows file URLs use normalized
  separators and correct escaping.
- Read-only `GET /queue/status` exposes cached job counts owned by this server;
  GPU allocation policy remains external.
- Preserve the original upstream job classification and distributed protocol.
- Documentation, service examples, and synthetic test addresses for publication.

Known limitations: initial queue loading precedes HTTP startup; long historical
queues can delay readiness. No persistent priorities or permission storage.
Physical GPU handover and external-agent integration require separate validation.

## v0.1.0-rc1 (release candidate)

- Minimal per-UUID GPU visibility and permission control without terminating
  previously admitted jobs.
- Standalone local browser control and managed authenticated loopback API.
- Separate binary name and Windows/Linux packaging; original engine unchanged.
- Example simulation jobs and permission-mode tests.
