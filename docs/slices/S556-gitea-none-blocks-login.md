# S556: Gitea access "none" blocks Gitea sign-in

## Goal
Close the Gitea remainder of threat-model gap G-1 (owner decision 2026-12-17). A person's Gitea access "none" only closed Authentik sign-in; a Gitea password set earlier kept working.

## Approach
Gitea's per-account `prohibit_login` is set in Gitea's own database through the image's `sqlite3`, run as the `git` user (`internal/appsso/gitea_block.go`), the way S416 already writes the sign-in source. Chosen over the admin API because it needs no admin access token: Homestead stores no extra credential, and no secret is ever on a command line (arguments are the mode, the name and the email). The script is pinned to Gitea 28.2.0 (version, tables, columns) and refuses otherwise. It touches only accounts linked to Homestead's `authentik` source (by user name or linked email), never the local administrator or other local accounts, and does nothing when there is no account or no database.

## Behaviour
- `internal/people`: access revoked, person disabled or removed -> block; Gitea granted, or person enabled while holding Gitea -> unblock. Hooks `BlockAppLogin` and `LoginState` (nil when unused) are wired in `internal/server/people.go`, only when Gitea sign-in is set up.
- Failure never fails the People change: a warning ("Gitea could not be told to block <name>; they may still sign in with a Gitea password") and an audit event `people.gitea-block` with outcome error.
- Retry: scheduler job `people:gitea-block` (every 10 minutes, only while Gitea sign-in is on) runs `ReconcileGitea`, which writes only where Gitea differs from People.
- Doctor live check `gitea-login-block` compares People with the flag: warn on mismatch, unknown when Gitea does not answer.

## prohibit_login coverage
Per Gitea's source (recalled, not verified live here), `prohibit_login` is refused for password and external sign-in, and for API/HTTP token and basic authentication and git over SSH; the account and repositories stay. Recorded in DEFERRED as to-verify live.

## Tests
`internal/people/s556_test.go` (none blocks, grant unblocks, disable/enable, remove, Gitea down warns and audits, no account means no write, reconcile), `internal/appsso/gitea_test.go` (exec as git user, pin, script scope), `internal/server/giteablock_test.go` (Doctor ok, mismatch, unknown). No routes or commands change, so PARITY is unchanged.
