# S549: People credential reveal is fail-closed

## Goal
Close threat-model gap G-3: the People page showed a generated password or recovery link even when the audit record could not be written.

## Changes
- `people.Service.AuditReveal` is a strict audit that returns its error; `MountSSO` wires it to the audit service's `Record`. Nil falls back to the normal audit.
- `ResetPassword` and `Resolve` (recreate) return `ErrRevealUnaudited` and no value when the strict write fails. `Add` keeps the person, drops the value, and adds a warning to reset their password.
- The server maps `ErrRevealUnaudited` to 500 with its message as the body.
- The detail never contains the value. The credential is already set in Authentik, so the owner resets again.

## Tests
`internal/people/s549_test.go`: failing strict audit on reset and on add, and a passing strict audit whose detail lacks the value.
