# OCR data handling policy

## Current development scope

NetForge stores original input bytes, reference text, raw provider responses,
extracted text, hashes, attempt history, and final reports in PostgreSQL and
local output files. The reference hash is an integrity identifier, not
encryption. The development Compose database has no application-level
encryption-at-rest or retention/deletion scheduler. Local PostgreSQL traffic
uses the host loopback interface; TLS is not configured for this development
stack.

**Do not submit company, customer, regulated, or otherwise confidential
documents to this development setup.** Use synthetic/public samples until an
owner approves controls for the target data classification.

## Before allowing sensitive documents

- Restrict database and artifact access to named operators and use separate,
  least-privilege credentials. Keep `.env` and its backups out of version
  control; use restrictive file permissions.
- Require encrypted disks/volumes and encrypted, access-controlled backups.
  Configure TLS when PostgreSQL or providers are reached beyond loopback.
- Adopt a retention period approved by the data owner. Implement scheduled
  deletion for source bytes, references, job outputs, report JSON, exports, and
  backups; verify deletion and backup-expiry behavior.
- Define who may export OCR text and where exports may be stored. Treat JSON
  and Markdown reports as containing the full source's extracted content.
- Record an incident owner and a process for access review, deletion requests,
  and credential rotation.

This file records a development restriction and a deployment checklist; it does
not claim that encryption, retention, deletion, or enterprise access controls
are implemented in NetForge.
