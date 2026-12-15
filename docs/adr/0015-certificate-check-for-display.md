# 0015 – Check the HTTPS certificate against the host name, for display only

- Status: accepted
- Date: 2026-12-15

## Context

Axis cameras ship with a self-signed certificate; ADR 0005 therefore accepts any certificate
for VAPIX and the browser forwarding. Some installations replace it with a certificate from a
public or company CA. Users want to see at a glance whether a camera is reached unencrypted,
encrypted with an unverifiable certificate, or with a certificate that is valid for its name.
The macOS app made the same decision (its ADR 0015); Linux is the functional reference and
follows it.

## Decision

- Enrichment does a separate TLS handshake (`axis.CertificateValid`) to the device address
  (`Device.IP`) on the HTTPS port, with the host name as SNI, and verifies the chain with
  `x509.Certificate.Verify` against the system trust store (including company CAs installed
  there) and the host name. The result is `Device.CertValid` (nil = unknown), merged like
  `HTTPS` (only for the same address), cached per address, port and name for 60 s.
- The name is `Device.WebHostname()`: a host name entered manually as is, otherwise the
  device's host name (mDNS names with `.local`, names with a dot as is). Without a name, or
  when the device speaks HTTP, `CertValid` is false.
- The check starts first and runs in parallel with the other enrichment queries; its result is
  collected at the end, so a slow device does not lose it to the 6 s enrichment time limit.
- Connection column: green closed lock = HTTPS with a valid certificate, grey closed lock =
  HTTPS without, red open lock = HTTP. The lock carries the color, the text stays neutral.
- Nothing else changes: connections still accept any certificate (ADR 0005), and the result is
  not exported (CSV/JSON) or shown by the CLI.

## Consequences

- One additional TLS handshake per HTTPS device and minute.
- A green lock says that the certificate is valid for the name, not that the app verified the
  connection it uses. The README security note says so.

## Alternatives considered

- **Verify certificates for all connections when they are valid** – changes ADR 0005 and
  breaks factory-state cameras; not needed for the display.
- **Evaluate the certificate during the HTTPS probe** – the probe is cached per address and runs
  before the host name is known for manual entries; a separate check keeps both simple.
