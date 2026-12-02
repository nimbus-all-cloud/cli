# Security policy

## Supported versions

| Release line | Security updates |
|--------------|------------------|
| 1.1.x | Yes |
| 1.0.x | Yes |
| 0.x and earlier | No |

Use the newest available 1.1 patch and identify reports by immutable image
digest where possible. A future release may revise this table; no commercial
support term is implied by the open-source security-update window.

Do not disclose a suspected Nimbus vulnerability in a public issue. Report it
through GitHub's private vulnerability reporting: open the repository's
**Security** tab and choose **Report a vulnerability** (or visit
<https://github.com/nimbus-emulator/nimbus/security/advisories/new>). This
opens a private advisory visible only to the maintainers, where details, a
fix, and coordinated disclosure can be discussed.

Include affected versions/digests, impact, minimal reproduction, and any safe
mitigation. Never send production credentials, customer state, private keys,
or an unredacted fidelity cassette. Receipt and remediation are best-effort
unless a commercial agreement states otherwise.

Supported security versions are announced per release; this repository does
not invent a support window that has not been funded and published. Verify
commercial/offline artifacts with `nimbus bundle verify` and the independently
distributed release public key before installation.
