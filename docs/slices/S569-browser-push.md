# S569 — Browser push

ADR-071 §5. Depends on S568.

## Goal
The first complete path from an outage to a phone: a user turns alerts on in a
browser and gets them while Homestead is closed.

## Changes
- `internal/alerts/push.go`: VAPID signing (RFC 8292) and message encryption
  (RFC 8291) with the Go standard library. The signing key is the system
  secret `sys_push_key`, made on first use.
- Only the push services of Chrome, Edge, Firefox and Safari are accepted, and
  redirects are not followed, so a user cannot make the daemon post to an
  address in the home.
- `internal/alerts/deliver.go` with migration 68: `alert_devices` and
  `alert_outbox`. A run adds one message per device. Who may get which alert is
  decided when it is sent. A failed send is retried for an hour; then the
  device is marked and Doctor warns (`alert-delivery`).
- The contact in the signature is a fixed example address. It names neither
  the owner nor the server.
- `alerts-sw.js`, a web manifest and icons, so iPhones can add the page to the
  Home Screen. The worker has no fetch handler and does not affect the apps on
  the same address.
- "Where to send them" in the Alerts dialog; `alerts test` and `alerts remove`.

## Tests
- The encryption example from RFC 8291, and the signature verified.
- One message per run, access read again at sending, retries, giving up, a
  browser that ended its subscription, refused addresses, limits.
- A person cannot remove another user's browser. The push address never leaves
  the server.
- The dialog and the worker's texts.

## Limits
- Signing out does not turn alerts off in that browser. The dialog removes it
  from any device.
- A browser that ended its subscription is removed without a message; the
  dialog shows that it is off.

## Out of scope
Email (S571) and ntfy (S572).
