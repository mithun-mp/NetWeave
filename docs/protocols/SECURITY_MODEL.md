# NetWeave Orchestration — Security Model & Filesystem Confinement

**Document ID:** `NW-PROT-SEC-01` | **Phase:** 01.6 | **Scope:** `MOD-19` & `MOD-21`.

## 1. TLS 1.3 Transport Policy (Go `crypto/tls`)
- Enforce **`MinVersion: tls.VersionTLS13`** on both desktop sender and headless receiver (rejects TLS 1.2/1.1/1.0/plaintext).
- **`SessionTicketsDisabled: true`** — forces fresh full mTLS handshake per worker connection (zero 0-RTT early-data replay risk; note Go `crypto/tls` does not expose a generic TCP 0-RTT API anyway).
- **Zero `InsecureSkipVerify: true` without replacement:** Standard CA verification is replaced **only** by an explicit non-permissive `VerifyConnection` callback (`PR-02`) checking TLS version `>= 1.3`, leaf cert validity/Ed25519 key type, constant-time **SHA-256 SPKI fingerprint** match against `peer_trust` (`revoked_at_utc IS NULL`), and role authorization.
- **Active revocation (`PR-02`):** Revoking a peer cancels its active worker `context`s in the receiver's session map in addition to rejecting new handshakes/resumes.
- Every worker connection is bound to `(PeerID, TransferID)` before `SEGMENT_DATA` is accepted.

## 2. Receiver Filesystem Confinement (Defense in Depth)
**Never trust remote `file_name` as a filesystem path.**
1. **Strict filename allowlist:** Single basename only (reject `/`, `\`, `..`, absolute paths, drive letters, NUL bytes, trailing dots/spaces, control chars, length `> 255`).
2. **Windows reserved names & NTFS ADS filter:** Reject `CON`, `PRN`, `AUX`, `NUL`, `COM1`–`COM9`, `LPT1`–`LPT9` (case-insensitive, with or without extension) and any `:` character (blocks Alternate Data Streams like `foo.txt:hidden`).
3. **Go `os.Root` traversal-resistant container (Go 1.24+; project uses Go `1.27.5`):**
   - Open receiver root via `os.OpenRoot(rootDir)` (uses `openat`/relative handle resolution on Linux and `NtCreateFile` relative to held root handle on Windows).
   - **Explicit caveat:** `os.Root` alone does not replace filename sanitization, ADS/reserved-name checks, or non-symlink Windows reparse-point inspection!
4. **Symlink & Windows reparse-point rejection:** Reject symlinks (`O_NOFOLLOW` on Linux) and inspect Windows `FILE_ATTRIBUTE_REPARSE_POINT` (junctions/mount points) before opening or publishing.
5. **Exclusive temp creation:** Create staged files exclusively (`O_CREATE|O_EXCL|O_RDWR`, mode `0600` on Linux, user-only ACL on Windows) inside `<root>/.netweave-staging/`.
6. **Offset & quota checks:** Validate `offset >= 0`, `length > 0`, `offset + length <= total_size_bytes`, concurrent `SUM(reserved_quota_bytes) + available_disk`, and `peer_trust.max_transfer_bytes` **before** writing.
7. **Collision policy & safe publication:** Explicit `fail` (default), `rename`, or `overwrite` inside `os.Root`; atomic rename only after full SHA-256 verification.
8. **Trusted local boundary:** Local OS administrators/root or processes running as the same OS user are outside the confinement threat boundary (documented honestly).
