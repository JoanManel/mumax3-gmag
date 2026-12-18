# Security and deployment scope

The MuMax Server extension is intended for trusted research
networks. It is not a hardened public multi-tenant compute service.

- The upstream distributed HTTP RPC, job controls, file service and debug
  handlers are retained. They are not protected by the new GPU-control token.
  Do not expose them directly to the Internet or untrusted clients.
- The server can listen on additional local interfaces, so the advertised
  listen address is not a complete access boundary. Restrict inbound traffic
  with host firewalls and network segmentation, including simulation GUI ports.
- Read-only GPU and queue telemetry is available to reachable clients without
  a token; consider that metadata sensitive in your deployment.
- GPU permission mutations require loopback source and Host. Standalone manual
  control is local-only, and managed mode additionally requires a private
  bearer token and rejects browser Origin requests. The two modes are exclusive.
- Optional remote managed authority uses a separate mutual-TLS listener with
  certificate validation and administrator leaf pinning. In that mode the local
  permission API is disabled. See docs/central-admin.md for its trust boundary.
- Explicit GPU UUIDs start disabled; permission state is not persistent.
  A completed drain is a local logical observation, not a physical GPU release
  certificate or verified remote publication. Independently check GPU processes
  and results before resource handover.
- Run the server with an appropriately restricted account. Only trusted users
  should submit simulations or modify job files. Protect service definitions
  and credentials. Do not commit real tokens, host inventories, private paths,
  logs, or research inputs/outputs. Use synthetic fixtures in public tests.

Report suspected security vulnerabilities privately to the repository
maintainer rather than including operational details or credentials in a public
issue. No formal independent security audit or hardened deployment guarantee
is claimed.
