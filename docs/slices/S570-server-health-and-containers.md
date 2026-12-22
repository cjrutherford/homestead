# S570 — Server health and all containers

ADR-071 §3. Depends on S567 and S568.

## Goal
The owner is told when the server itself needs attention, or when any
container on it stops, including those Homestead did not install.

## Changes
- `internal/server/hostmonitors.go` measures and `kuma.js` passes the result to
  push monitors in the same run. Kuma gets no Docker socket. If Homestead stops
  reporting, the monitors go down after three minutes.
- Every container outside Homestead gets a monitor after it has run for ten
  minutes. It is down when the container does not run or fails its own health
  check, and goes when the container is removed.
- Five health monitors: app containers (not while an operation changes the
  app), disk space (the system disk and assigned storage, under 10 GiB or not
  mounted), backups (the last scheduled run failed or could not start),
  certificates (failed or refused renewals, expired ones), and Doctor's other
  failed checks. All but the containers are measured every ten minutes.
- Alerts for health say "needs attention" and "is fine again". Only the owner
  gets these and the container alerts.
- If the container engine cannot be read, the run stops and changes nothing.

## Tests
- The push reports against real containers of both Kuma versions
  (`HOMESTEAD_KUMA_TEST_IMAGE`), including a paused monitor.
- Which containers get and keep a monitor, each health measurement, the
  ten-minute cache, plans sending no reports, alert words, CLI and page.

## Out of scope
Email (S571) and ntfy (S572). Live probes, such as asking each app's address,
are not part of the health monitors: the app monitors cover that.
