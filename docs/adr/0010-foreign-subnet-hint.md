# ADR 0010: Cameras in a foreign subnet – hint instead of automatic address configuration

- Status: Accepted
- Date: 2026-12-01

## Context

mDNS and SSDP are link-local multicast, so cameras are discovered even when their IPv4 address
is in a subnet this computer has no address in (a typical case after a factory reset or when a
camera keeps a static address from another network). Discovery works, but every unicast
operation – VAPIX, the HTTPS probe, ping – leaves through the default router and fails. The
device appeared as "No VAPIX response" or "Offline", which suggests a broken camera instead of a
routing problem.

The AXIS IP Utility solves this by adding a secondary address in the camera's subnet. Doing that
needs `CAP_NET_ADMIN`: an ordinary desktop application does not have it, and a Flatpak cannot get
it at all (no file capabilities, no system services, sandboxed network namespace). The same
applies to the ARP/ping IP assignment, which needs `CAP_NET_RAW`. Both would require a separate
privileged helper with polkit/D-Bus – an installation step that contradicts the "one package,
no setup" goal of the project (ADR 0007).

## Decision

- Detect the situation in the device core: `enrich` sets `Device.NoRouteIPv4` when a device was
  found via mDNS/SSDP, did not answer, and its IPv4 address is outside every directly attached
  prefix (`ForeignIPv4`, which – unlike `IsRemoteIP` – also counts 169.254/16 as foreign when
  the computer has no link-local address itself).
- Only claim it for multicast results. mDNS/SSDP do not cross routers, so the device is
  certainly on this link; a manually entered address may well be reachable through a router and
  must keep the "No VAPIX response"/"Offline" status.
- Show a distinct status ("Different subnet") instead of "Offline"/"No VAPIX response" and mark
  the Route column with ⚠ instead of 🌐 ("via router" would be wrong – there is no router).
- Offer the fix as a copyable command (`ReachHint`): `sudo ip addr add <addr>/24 dev <iface>`
  with a free-looking address in the camera's /24, the interface the device was found on, and
  the matching `ip addr del` as undo. The GUI shows it in a dialog with a "Copy command" button;
  the CLI prints it in `list` and after connection failures.
- Never change the network configuration automatically. Keep the classification self-healing:
  enrichment repeats every `CheckInterval`, so the status disappears within ~10 s once an
  address exists or the device answers again.
- Assume a /24 netmask (169.254.0.0/16 for link-local addresses): the device's netmask is
  unknown, and a prefix containing the camera is always sufficient for on-link reachability.
  Link-local cameras share one address, so they produce one hint instead of one per camera.

## Consequences

- The common case ("found, but nothing works") becomes an actionable message with a command
  instead of a misleading device status.
- No new privileges, no helper, no packaging change – the behaviour is identical in the
  distribution packages and in Flatpak.
- Users still have to run the command themselves (or add the address in NetworkManager). A
  one-click solution needs a privileged helper; if that ever becomes a requirement, it belongs
  in a separate `ip-tool-for-axis-nethelper` package with a polkit policy, not in the GUI.
- The suggested address is a heuristic: it avoids known cameras and local addresses, but a
  device that is invisible to discovery can still occupy it (ARP conflict, resolved by the
  kernel's duplicate address detection).
- Manual entries and routed networks are deliberately excluded, so a VPN/routed camera that is
  temporarily unreachable is not misdiagnosed as "different subnet".
