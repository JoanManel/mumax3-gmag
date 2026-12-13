# R5 — Evidence preservation, backup and migration

## Detached evidence inventory

After the operator stops the cooperating worker and excludes all other writers, preserve original DB, witness, sidecars and spool separately. Never delete a journal to make a snapshot readable. Copy a coherent rollback-journal DB into a NEW private detached directory as worker.sqlite3, optional continuity.json and the known operation-derived files in spool/. Do not include controller locks, credential files or configuration secrets. Use OS access controls and encrypted backup storage; spool can contain private research data. The independent original managed witness must stay outside routine DB restoration.

Run the same server binary with one exclusive option: -recovery-bundle-seal <absolute detached directory>, then -recovery-bundle-verify <absolute detached directory>. Seal creates evidence-manifest.json exclusively; verify checks exact canonical inventory, sizes and SHA-256, with no writes. No source copy, database restoration, authority or server startup. Limit 4096 files and 8 GiB; separate large evidence preservation is required beyond this scope. Copying is operator responsibility; use stable detached contents, not a live service directory. The manifest is not signed and cannot prove authenticity, original lineage, completeness of the acquisition, physical identity or safe reactivation. Retain its digest independently if tampering is a concern. Never replace a manifest to conceal a discrepancy.

## Recovery / migration decision gates

- Original standalone store, interrupted epoch: R3c1 only under original exclusive ownership and complete evidence. No automatic replay on restored databases.
- Managed dirty epoch: R3c2a inspection; joint R3c2b agreement required. Lost/mismatched witness, DB or enrollment: preserve originals, freeze assignments at GPUadmin, reconcile independent intent and receipt history, origin jobs and physical state. No unilateral reset or re-enrollment.
- Restored backup or relocated DB: detached inspection only. In-place rollback cannot be ruled out by a matching historical checkpoint. Do not copy the witness over the original or edit IDs/revisions.
- Legacy/protected origin or jobs-root migration: stop admissions, complete accepted simulations, independently verify all publications and ledger state, retain input/output/staging/root marker and DB together. Test a separate disposable copy, not a second live authority for the same root. Preserve user directory layout and scientific outputs. A changed root binding requires a separately reviewed migration, not deleting its marker.
- Worker mode change, changed inventory, binary/configuration enrollment: quiescent explicit administrative transition; no automatic standalone fallback. Keep prior authority fenced until new identity/enrollment is reviewed by both sides.
- Unsealed partial uploads and partial destination copies: preserve evidence; no blind overwrite, cleanup or rerun.

This is an evidence integrity tool and a migration procedure proposal, not a production backup/restore utility. Full origin dataset backup, scalable large-output verification, atomic recovery audit and actual authority re-enrollment remain explicit release/installation gates. The canonical GPUadmin v1.0–v1.2 contract is unchanged. No operational migration is authorized.
