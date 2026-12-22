# S568 — Alert events and subscriptions

ADR-071 §2, §4. Depends on S567.

## Goal
Homestead turns monitor states into alerts, and each user chooses which apps
they get alerts for. The owner can set this for each person too.

## Changes
- `internal/alerts` runs after each saved monitoring run. A new state counts
  when two runs in a row see it; a pause between them starts over. States: down, unreachable (the app runs but
  its public address does not answer) and up. Events are kept for 30 days;
  the last 7 days are shown.
- Operations now record the app they change (`operations.app`, migration 67).
  Alerts wait while an operation changes that app and for two minutes after
  it. An edge, tunnel or sign-in operation holds the alerts of every app. A
  backup does not, because the app keeps running.
- Choices (`alert_choices`) are per user and app. The owner starts with all
  on, everyone else with all off. A person sees and sets only apps they can
  open. Losing the app, being removed, or the app's removal deletes the choice.
- `alerts` and `alerts on|off NAME`, with `--person` for the owner; "Alerts"
  on the apps page and for each person on the People page.

## Tests
- Two-run rule, holding, unreachable, grants, the owner's defaults.
- Changing: running, settling, every-app operations.
- Routes: a person cannot read or set another person's alerts, or an app they
  cannot open.
- CLI and both dashboard places.

## Out of scope
Sending. Alerts are recorded and shown, and nothing leaves the server until
S569. Containers and server health are S570.
