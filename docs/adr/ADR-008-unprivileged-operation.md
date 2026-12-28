# ADR-008: Unprivileged Core Operation First

- **Status:** Accepted | **Validation:** Windows `P01` non-admin verified; Linux `>= 5.7` unverified
- **Context:** Requiring Administrator/root privileges, persistent background services, or OS route/firewall edits increases attack surface, setup friction, and academic review risk.
- **Decision:** Target **standard unprivileged user** execution for all mandatory MVP capabilities on Windows 10/11 (`IP_UNICAST_IF`) and Linux `>= 5.7` (one-shot `SO_BINDTODEVICE` on fresh unbound sockets). Never modify OS routes, DNS, firewall rules, metrics, or registry keys. *(Target capability — verified for `P01` on Windows 11 only; Linux runtime remains unverified.)*
- **Alternatives:** Always-elevated daemon / Windows Service; kernel driver.
- **Consequences:** Safer security posture, zero UAC prompts, straightforward defense demo. Trade-off: cannot perform transparent system-wide routing or Linux socket rebinding (`CAP_NET_RAW`); packet capture verification (`P04`) relies on existing Npcap permissions or explicit opt-in elevation.
- **Risk:** Medium (must verify Linux kernel version and unprivileged bind behavior on target Kali/Ubuntu host).
