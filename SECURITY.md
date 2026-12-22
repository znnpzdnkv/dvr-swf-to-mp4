# Security Policy

## Reporting a vulnerability

If you find a security problem (for example, a crafted input that makes the program write outside
the chosen output folder), please open a **private** report through
[GitHub Security Advisories](../../security/advisories/new) rather than a public issue.

## Scope notes

- DVR Stream Rescue processes untrusted files: it only reads the input files and writes into the
  output folder you choose. Malformed input should never cause writes elsewhere or code execution;
  crashes on malformed input are bugs, please report them.
- The program makes no network connections and collects no telemetry.
- Release builds are not code-signed by commercial certificates. Verify a download against the
  `SHA256SUMS.txt` attached to the same release.
