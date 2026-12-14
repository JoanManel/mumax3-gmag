# Minimal upstream extension — experimental checkpoint

Baseline: 6e5c98bb66735e09d35f28145f337755c0893e79. Existing candidate retained at 702c9339c3ce399c26146424b9862ea90387da14.
This checkpoint ports the in-memory admission manager and adds a legacy
GiveJob admission adapter with synthetic tests. It is intentionally not wired
into production startup yet: verified UUID binding, persistent uncertainty
and publication evidence are prerequisites. Original runtime is unchanged.
Every peer request needs its own admission token; a veto prevents the next
request, not completion of an already accepted job. Legacy RPC errors are
ambiguous and block retry and drain. No exactly-once claim is made.
No API or wire contract change; not an operational GPUadmin candidate.
Next: connect the adapter to compute.go while retaining NewProcess and
Process.Run, after establishing trustworthy completion and error handling.
