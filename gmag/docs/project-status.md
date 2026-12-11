# Project status and continuity — GMAG MuMax-server

2026-12-11. Public fork of mumax/3, exact baseline 6e5c98bb66735e09d35f28145f337755c0893e79. Integration branch gmag-server, upstream master unchanged; contracts on docs/gmag-gpu-control-contract. No changes to the original simulator or server in this batch. Private operational information and equipment details remain outside this fork.

## Evidence supplied by the operator before the fork
- M0: Go 1.26.8 linux/amd64, CGO_ENABLED=0, successful Linux static x86-64 ELF and Windows x86-64 PE32+ builds from the baseline commit. Linux executable -h succeeded from local disk after correcting copied-file permissions. Windows execution not yet performed.
- M1.1: rebuilt upstream server, successful HTTP and RPC WhatsTheTime in an isolated network namespace with no visible GPUs.
- M1.2: minimal real CUDA simulation with rebuilt server, one visible physical GPU, 16x16x1 mesh; exitstatus 0, table.txt and OVF generated, fair-share updated, queue FINISHED. Minor anomaly in the loopback GUI address log, without impact on results, still pending. No distributed multi-node test or modified-server validation.
- M1.3 Windows deferred by explicit operator instruction, as are all new tests on laboratory computers while production simulations are running. Do not stop any node, including the originating queue node. No deployment.

## Decisions and plan
Go; retain upstream simulator and reuse protocol/scheduler when compatible; independent future external general coordinator. Proposed UUID-based GPU manager with separate permission/activity/certainty, draining, persistence, authenticated API and mock-mumax. See [architecture](architecture.md), [GPU control contract](gpu-control-contract.md) and [validation plan](validation-plan.md). No new implementation or tests executed.
M0 completed; M1 Linux validated, Windows pending; M2 interoperability pending; M3/M4/M5 design, implementation and tests pending; M6 deployment pending. Isolated software design and tests may proceed without replacing physical validation.
Next step: review contracts, define internal Go interface and CUDA-independent manager tests; determine UUID/ordinal correlation and uncertain claim semantics before integrating the loop. Mock and unit tests before changing the scheduler. Do not merge into gmag-server without review/authorization. Do not run tests on laboratory computers now.

## Language policy
Public repository documentation, source code, comments, filenames, identifiers, UI text, commit messages, pull requests and issues use English. Private working conversations and internal laboratory documentation may remain in Catalan. The initial Catalan documentation was translated and renamed before integration; technical scope, baseline and validation status are unchanged. See [AGENTS.md](../../AGENTS.md).
