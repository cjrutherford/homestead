# S572 — Alerts through ntfy

ADR-071 §5. Depends on S571.

## Goal
Alerts reach the ntfy app on Android and iPhone through the owner's own server.

## Changes
- `catalog/ntfy.yaml`: ntfy 2.38.4, on its own name because it cannot run under
  a path. No sign-up, and nothing can be read or sent without an account. The
  message cache stays in memory, so messages reach no disk or backup.
- First run creates `homestead-admin` with a sealed password.
- `internal/alerts/ntfy.go`: turning ntfy on makes one account per person that
  can only read that person's topic, and shows its login once. Doing it again
  keeps the topic and makes a new password. Messages go in with `docker exec`,
  passwords on stdin only (ADR-021).
- Turning ntfy off deletes the account. An hourly sweep deletes the accounts of
  removed people. It touches only the accounts Homestead named.
- ntfy is one more row in `alert_devices`, with the same outbox, retries, test
  and Doctor warning.
- iPhones: Homestead itself sends the message ID and a hash of the topic's
  address to ntfy.sh, so the owner can switch it without changing the app. Off
  by default (`ntfy_settings`, migration 70). If only this signal fails, the
  message is not sent again.
- `POST /api/v1/me/alerts/ntfy`; `GET` and `PUT /api/v1/ntfy`, owner only.
- ntfy in the Alerts dialog, "Alerts through ntfy" on the Monitoring page,
  `homesteadctl alerts ntfy` and `homesteadctl ntfy`.

## Tests
- One topic per person, setting up again, removal and sweep, an account that is
  gone, ntfy not running or not installed, retries, the iPhone signal, a title
  with line breaks. CLI, page and dialog.
- Checked by hand against ntfy 2.38.4 in a container without capabilities: first
  run twice, sending, that one reader cannot read another topic and nobody can
  without an account, and the sweep. The iPhone signal was not tried with a
  phone.

## Out of scope
Using ntfy for anything but Homestead's alerts.
