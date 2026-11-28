# S520 — BookStack first run waits for the image's own setup before any migration recovery

## Goal

Never run artisan while the BookStack image's init may still be running.

## Dependencies

S366, S516.

## Scope

- First run first waits until BookStack serves HTTP: `curl --fail` on
  `http://127.0.0.1:80/login` inside the container. The image starts nginx
  and php-fpm only after its init, including its own migrations, finishes.
- Wait bounded at 120 x 5s (ten minutes, `BookStackTries`/`BookStackPause`),
  separate from the shared wait. Timeout error: "waiting for BookStack's
  first start to finish setting up its database", plus the seeded-password note.
- Only after HTTP is up does the existing check run: tables present ->
  carry on; missing -> the S516 one-off `artisan migrate` (once). A failed
  migrate is reported as before.
- The seeded admin password change happens after this wait (it is part of
  the same step loop that follows).

## Verification

`go build ./...`, `go vet ./...`, `go test ./...`. Tests: tables appear
while waiting for HTTP (no migrate); HTTP up and no tables (one migrate);
migrate never before HTTP; timeout error; wait is at least ten minutes.

## Results

Why S516's recovery raced: the image's init prints "Waiting for DB to be
available" and then migrates itself, several seconds per migration on the
Shangri-La host. S516 treated "no `migrations` table" as proof the image's
migration had already failed, but during init the tables simply did not exist
yet. Homestead ran artisan concurrently with init, which failed on
`laravel.log` / `bootstrap/cache` not being writable, failing `catalog.install`
while the image's migrations went on to finish. The original S516 trigger
(DB not ready at image start) is already prevented by the healthcheck plus
`depends_on: service_healthy`. No routes, CLI or dashboard changed, so
`docs/PARITY.md` is untouched. Not run live; needs a live check on Shangri-La.
