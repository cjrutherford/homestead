# S571 — Alerts by email

ADR-071 §5. Depends on S569.

## Goal
Alerts reach people who do not use browser push, through the owner's own mail
server.

## Changes
- `internal/alerts/mail.go` with migration 69: one mail server (`mail_server`),
  its password sealed as `sys_mail_password`. TLS from the start or STARTTLS;
  the certificate is always checked, and nothing is sent without encryption.
- `GET`, `PUT` and `DELETE /api/v1/mail`, owner only. Saving signs in first. An
  empty password keeps the stored one, only for the same host, port and
  username. Removing the server turns email off for everyone.
- `POST /api/v1/me/alerts/email` turns email on. A person's address comes from
  their record when the message is sent; only the owner enters one.
- Email is one more row in `alert_devices`, so it has the same outbox, retries,
  test, removal and Doctor warning as browsers. Email is sent after the browser
  messages, so a mail server that does not answer does not delay them.
- Texts for people and the audit log name the problem and the reply code, never
  an address. The owner also sees what the server said when saving.
- "Mail server" on the Monitoring page, email under "Where to send them",
  `homesteadctl mail` and `homesteadctl alerts email`.

## Tests
- A small mail server with its own certificate: both kinds of encryption, one
  message per run, sign-in only after encryption, an unknown certificate, no
  STARTTLS, a wrong password, a refused recipient, retries and recovery.
- The stored password is not used for another host. Header and recipient
  injection. A person cannot reach the mail settings or choose an address.
- CLI, page and dialog.

## Out of scope
ntfy (S572). Using the mail server for Authentik's password recovery.
