# 0018 – Open and copy camera addresses

- Status: accepted
- Date: 2026-12-21

## Context

ADR 0017 made a click on a link-local IPv6 address copy the URL, unlike the hostname and
IPv4 links, which open the browser. The browser could only be opened via the row menu.

## Decision

- Clicking a hostname, IPv4 or IPv6 link opens the camera web interface. Link-local IPv6
  uses the local forwarding from ADR 0005 because browsers cannot be launched with a zone
  in the URL. IPv4 addresses marked "Different subnet" still open the hint from ADR 0010.
- The row context menu offers separate copy actions for displayed hostnames and IP
  addresses and for their web URLs, if available. A copied link-local URL retains its
  encoded zone when known, not the forwarded loopback address.
- Toasts report failures and invalid input, not successful operations. Copying and deleting
  entries are silent on success. Identify retains its stop control in a dialog.

## Consequences

Links have the same primary action across address families, although the browser displays
a loopback address for a forwarded connection. Repeated actions no longer queue success toasts.
