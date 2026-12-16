# MuMax Admin — monitoring and optional remote control

An independent, experimental monitor for MuMax3 GMAG RC2 or compatible servers.
No changes to the compute server or GPUAdmin are needed. No GPU or CUDA is
required on the monitor machine.

Build from the repository root:

```sh
CGO_ENABLED=0 go build -trimpath -o mumax3-admin ./cmd/mumax3-admin
go test ./cmd/mumax3-admin
```

On Windows use PowerShell and name the output `mumax3-admin.exe`.

Run with an explicit authorized IPv4 scan scope:

```sh
./mumax3-admin -scan=192.0.2.1-20 -ports=35360
```

Replace the example documentation network with your own addresses.
Open http://127.0.0.1:35362/. The dashboard host defaults to loopback;
use an SSH tunnel to view it remotely, or explicitly bind to a trusted
interface with `-l`. There is no dashboard authentication or TLS yet:
do not expose it to untrusted networks. Only scan networks you administer.
The input supports comma-separated IPv4 ranges and inclusive port ranges
(up to 32 ports and 2048 unique targets).

Discovery uses the MuMax server scan syntax but probes only GET
`/gpu-control/status` and GET `/queue/status`. It never uses the upstream
Ping RPC (which would register the monitor as a compute peer), never
follows redirects, and does not send authorization credentials. It does
not discover unmodified upstream servers without these APIs. Configure
one canonical address per server; aliases are not deduplicated.
Display names are resolved using the monitor host’s system resolver (local
hosts file or DNS, depending on OS configuration). Unresolved nodes display
their address alone; names are never used as request destinations.
The monitor scans periodically (default 60 seconds) and polls discovered
nodes (default 5 seconds). Requests are bounded by a timeout and a
32-worker pool. Full scans may delay subsequent refreshes. The browser
refreshes every 5 seconds. The inventory is in memory only.

A node is online when both APIs return valid data, partial when only one
does, and unavailable when neither does. Previously discovered
unavailable nodes remain listed until restart. Missing telemetry is
excluded from totals, never interpreted as an empty queue or a free GPU.
Coverage is shown separately. Queue counts refer to jobs owned by each
node, regardless of where execution takes place. GPU busy describes the
MuMax lifecycle only, not GPU utilization by other software.
An empty GPU array means no UUID telemetry, not necessarily no hardware.

## Authority and safety

The read-only monitor has no mutation routes. Remote control requires explicit
configuration as described below, while the managed loopback contract remains
unchanged by default. Disable prevents new admissions and preserves admitted
work. No automatic fallback or reassignment on loss of communication.

## Phase 2 — authenticated remote authority (experimental)

The existing RC2 endpoints and local managed bearer-token contract remain
unchanged when `-gpu-authority=local` (the default). Remote authority is
a separate, explicit configuration: `-gpu-mode=managed -gpu-authority=remote`.
It rejects the existing local permission endpoint, while the browser
manual endpoint stays disabled in managed mode. GPUs still start disabled.
Switching authority requires a server restart; drain all existing work first.

The optional read-only `GET /node/info` reports mode, authority and optional
GPU metadata (model and total MiB, matched by physical UUID using nvidia-smi
at startup). Older servers remain visible with unknown mode/model. Missing
metadata does not imply absence of hardware.

Remote control uses a **separate HTTPS listener**, TLS 1.3, client
certificate verification and an exact SHA-256 pin of the authorized
administrator's leaf certificate. No bearer token is sent over the network.
The administrator verifies the server CA and the scanned IP's certificate
SAN. Do not use shared server private keys or disable certificate checks.

Example provisioning (documentation-only addresses; use your own authorized
network and one unique server key/certificate per node). On a secure
provisioning machine, outside any repository, create a dedicated CA and
issue a client and server certificate. Keep the CA key offline and
protect private keys from other users.

```sh
umask 077
openssl req -x509 -newkey ec -pkeyopt ec_paramgen_curve:prime256v1 \
  -nodes -days 365 -subj '/CN=MuMax administration CA' \
  -addext 'basicConstraints=critical,CA:TRUE' \
  -addext 'keyUsage=critical,keyCertSign,cRLSign' \
  -keyout ca.key -out ca.pem

openssl req -new -newkey ec -pkeyopt ec_paramgen_curve:prime256v1 \
  -nodes -subj '/CN=MuMax administrator' -keyout admin.key -out admin.csr
printf 'basicConstraints=CA:FALSE\nkeyUsage=digitalSignature\nextendedKeyUsage=clientAuth\n' > admin.ext
openssl x509 -req -in admin.csr -CA ca.pem -CAkey ca.key -CAcreateserial \
  -days 90 -extfile admin.ext -out admin.pem

# Repeat with a distinct key, certificate and correct IP SAN for each node.
openssl req -new -newkey ec -pkeyopt ec_paramgen_curve:prime256v1 \
  -nodes -subj '/CN=Compute node' -keyout node.key -out node.csr
printf 'basicConstraints=CA:FALSE\nkeyUsage=digitalSignature\nextendedKeyUsage=serverAuth\nsubjectAltName=IP:192.0.2.10\n' > node.ext
openssl x509 -req -in node.csr -CA ca.pem -CAkey ca.key -CAcreateserial \
  -days 90 -extfile node.ext -out node.pem

# Pin the administrator leaf certificate (64 hexadecimal digits).
openssl x509 -in admin.pem -outform DER | openssl dgst -sha256
```

Copy only `node.pem`, `node.key` and `ca.pem` to that node, and
`admin.pem`, `admin.key` and `ca.pem` to the administrator. The CA private
key never belongs on either runtime host. Restrict key file permissions to
the service account (including Windows ACLs). Replace example addresses
and paths; add the following flags to the existing server invocation:

```sh
-gpu-mode=managed -gpu-authority=remote -gpu-admin-listen=192.0.2.10:35363 \
-gpu-admin-cert=node.pem -gpu-admin-key=node.key \
-gpu-admin-client-ca=ca.pem -gpu-admin-client-sha256=ADMIN_CERT_SHA256
```

Keep the existing `-gpu-uuids` and other compute flags. Restrict the new
port to the authorized administrator's IP using the host firewall.

Start the administrator with:

```sh
./mumax3-admin -scan=192.0.2.1-20 -ports=35360 -control-port=35363 \
  -control-ca=ca.pem -control-cert=admin.pem -control-key=admin.key
```

Discovery and read-only monitoring still function without control
credentials. The HTTPS control port must be the same across controlled
nodes. Control buttons appear only after successful authenticated
status and mode queries. Nodes without the new authority remain read-only.
The control dashboard binds to a literal loopback IP only, enforces its
Host and same-origin requests, and uses a random CSRF token for POSTs.
Access it locally or via a secured SSH tunnel. Anyone with local access
to that dashboard can control enrolled nodes; it is not a multi-user
authentication system. Do not proxy it onto an untrusted network.

Remote endpoints (on the separate TLS listener only):
- GET /node/info
- GET /gpu-control/status
- POST /gpu-control/permission (same UUID + enabled JSON contract)
- POST /gpu-control/all (body: {"enabled":false} or true; atomic per node)

Disable changes admission permission only; never kills existing work.
Busy remains the RC2 lifecycle indication until the admitted work returns,
including its existing result update attempt. A drained GPU (disabled and
not busy) is not by itself proof of successful result publication or that no
other GPU application is running. No automatic fallback or permission
change on network loss. A failed control reply means the outcome is
uncertain; re-read state before retrying.

Legacy distributed HTTP and filesystem/RPC routes are intentionally not
changed by this feature; they are not secured by the new TLS port. Keep
them inside the trusted compute network. Rotate certificates and update
the client pin before certificate expiry; there is no automatic PKI manager.
