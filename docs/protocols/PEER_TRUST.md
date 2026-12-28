# NetWeave Orchestration — Peer Identity & Trust Enrollment (`MVP`)

**Document ID:** `NW-PROT-TRUST-01` | **Phase:** 01.6 | **Scope:** `MOD-21` (`internal/security`).

## Concrete MVP Model: Enrolled Self-Signed Ed25519 mTLS + Out-of-Band Pinning
Chosen over custom crypto or full PKI CA infrastructure for simplicity and security inside 60 days:

| Lifecycle Stage | Mechanism |
|---|---|
| **Key & Cert Generation** | Each peer generates an **Ed25519** keypair + X.509 self-signed cert (Go stdlib `crypto/ed25519`, `crypto/x509`, `crypto/rand`; 365-day validity). Private key stored outside Git/SQLite (`0600` Linux / user-only ACL Windows). |
| **`PeerID` Derivation** | `peer_<first 16 hex of SHA-256(DER(SubjectPublicKeyInfo))>` — cryptographic, stable across IP/hostname changes, never derived from untrusted IP. |
| **Trust Bootstrap & OOB Verify** | Operator exchanges full 64-hex **SPKI SHA-256 fingerprint** out-of-band (QR/copy/CLI `--print-fingerprint`) and runs explicit enroll command on both ends. |
| **Mutual Verification (`PR-02`)** | Both ends set `MinVersion: tls.VersionTLS13`, `SessionTicketsDisabled: true`, `ClientAuth: tls.RequireAnyClientCert` (server), and **`VerifyConnection`** (Go `crypto/tls`, runs on *every* handshake!). Because self-signed pinning replaces WebPKI CA chains, `InsecureSkipVerify: true` is paired strictly with a non-permissive `VerifyConnection` checking: (1) TLS version `>= 1.3`, (2) leaf cert present, (3) `NotBefore <= now <= NotAfter`, (4) Ed25519 key type & `KeyUsage`, (5) proof of private-key possession (completed by TLS handshake), (6) exact 64-hex SPKI SHA-256 match via `subtle.ConstantTimeCompare` against enrolled `peer_trust`, (7) `revoked_at_utc IS NULL`, and (8) peer role authorization. Unknown peers abort **during handshake**. |
| **Per-Transfer Authorization** | Receiver checks enrolled `peer_trust.role IN ('sender','both')`, `max_transfer_bytes`, and `allowed_root_rel`. |
| **Key Rotation & Renewal** | Operator enrolls new cert alongside old fingerprint (brief overlap), verifies transfer, then revokes old `PeerID`. |
| **Revocation (`PR-02`)** | Checking `revoked_at_utc` at handshake blocks *new* connections and resume requests immediately; **in addition**, `ReceiverServer` explicitly cancels active worker `context`s for any revoked `PeerID` in its active session map so ongoing transfers terminate promptly (does **not** claim instantaneous drop from DB check alone!). |
