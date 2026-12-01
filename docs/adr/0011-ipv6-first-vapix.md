# ADR 0011: IPv6-first VAPIX connections

- Status: Accepted
- Date: 2026-12-01

## Context

Cameras often announce IPv4 and IPv6 (mDNS, the kernel neighbor table), but the app always
talked to `Device.IP` – usually the IPv4 address. Users who run IPv6-only networks, or who
configured the camera's IPv4 address badly, could therefore not use the app even though the
device was reachable via IPv6. The reverse case exists too: a device with a link-local IPv6
address that only answers via IPv4.

## Decision

- `Device.Endpoints()` lists the addresses to try for VAPIX: the IPv6 address first (link-local
  with its zone, so dialing works while the URL stays zone-less), then IPv4, then the hostname
  for a fresh DNS lookup. It is empty for IPv6-only devices and for devices without IPv6.
- `Client.Prefer` stores that list; `Client.dial` tries the candidates in order, gives the
  preferred one 2 s, remembers the address that answered and puts it first next time. A
  candidate that fails (connection refused, no route, timeout) is skipped, so a broken IPv6
  setup only costs the first request.
- The HTTPS probe uses the same dialing, so protocol detection and the actual traffic always
  use the same address.
- URLs keep the device's own address as host; only the dial target changes. Digest
  authentication, redirects and the `Host` header are unaffected.
- The ping order (IPv4 first) stays as it is: it is only a reachability check, and the address
  used is shown in the Ping tooltip.
- Commissioning offers "Enable IPv6" and defaults to on (`Network.IPv6` group via `param.cgi`,
  the parameter name is matched loosely because firmware versions differ).

## Consequences

- One code path handles IPv4-only, IPv6-only and dual-stack devices without configuration.
- A device that answers on both is configured via IPv6; the IPv4 address remains the fallback
  and the identity in the list.
- The first request to a dual-stack device with broken IPv6 waits up to 2 s longer.
- Disabling IPv6 during commissioning can cut the connection before the answer arrives; that
  case is treated as "applied" (`ignoreDisconnect`), because the device did receive the request.
