package appsso

import (
	"context"
	"fmt"
	"strings"
)

// S556: a person whose Gitea access is "none" must not sign in to Gitea
// with a password they set earlier. Gitea has a per-account switch for
// this, `prohibit_login`, which Gitea checks for the local password, for
// access tokens and for sign-in through an external source; the account
// and its repositories stay.
//
// The switch is set in Gitea's own database through the image's sqlite3,
// the way S416 already writes the sign-in source (the owner allowed app
// database writes for sign-in). That needs no Gitea admin API token, so
// Homestead keeps no extra credential, and nothing secret is on a command
// line: the only arguments are the mode and the person's name and email.
// Only accounts linked to Homestead's Authentik source are touched, never
// the local administrator or any other local account.

// GiteaVerified is the Gitea version giteaBlockScript was verified
// against; TestGiteaBlockPinnedToVerifiedVersion ties it to the package.
const GiteaVerified = "28.2.0"

// Gitea account states reported by GiteaLoginState.
const (
	GiteaNoAccount = "none"
	GiteaBlocked   = "blocked"
	GiteaOpen      = "open"
)

// VERIFIED AGAINST Gitea 28.2.0: tables user (lower_name, prohibit_login)
// and external_login_user (user_id, login_source_id, email, external_id),
// login_source (id, name, type 6), `gitea --version`.
const giteaBlockScript = `set -eu
VERIFIED=` + GiteaVerified + `
DB=/data/gitea/gitea.db
MODE="${1:-}"; NAME="${2:-}"; MAIL="${3:-}"
case "$MODE" in block|unblock|state) ;; *) echo "gitea block: bad mode" >&2; exit 1 ;; esac
[ -n "$NAME" ] || { echo "gitea block: no name" >&2; exit 1; }
[ -f "$DB" ] || { echo none; exit 0; }
q() { sqlite3 -bail -cmd '.timeout 30000' "$DB" "$1"; }
esc() { printf %s "$1" | sed "s/'/''/g" | tr 'A-Z' 'a-z'; }
seen=$(gitea --version 2>/dev/null | sed -n 's/^[Gg]itea version \([0-9][0-9.]*\).*/\1/p')
[ "$seen" = "$VERIFIED" ] || { echo "gitea block: this is Gitea ${seen:-unknown} but the script was verified against $VERIFIED" >&2; exit 1; }
n=$(q "SELECT (SELECT count(*) FROM pragma_table_info('user') WHERE name IN ('id','lower_name','prohibit_login')) + (SELECT count(*) FROM pragma_table_info('external_login_user') WHERE name IN ('user_id','login_source_id','email')) + (SELECT count(*) FROM pragma_table_info('login_source') WHERE name IN ('id','name','type'))")
[ "$n" = 9 ] || { echo "gitea block: Gitea's tables lack expected columns (found $n of 9)" >&2; exit 1; }
N=$(esc "$NAME"); M=$(esc "$MAIL")
WHO="id IN (SELECT u.id FROM user u JOIN external_login_user e ON e.user_id=u.id JOIN login_source s ON s.id=e.login_source_id WHERE s.name='authentik' AND s.type=6 AND (u.lower_name='$N' OR ('$M'<>'' AND lower(e.email)='$M')))"
total=$(q "SELECT count(*) FROM user WHERE $WHO")
[ "$total" != 0 ] || { echo none; exit 0; }
case "$MODE" in
state) [ "$(q "SELECT count(*) FROM user WHERE $WHO AND prohibit_login=0")" = 0 ] && echo blocked || echo open ;;
block) q "UPDATE user SET prohibit_login=1 WHERE $WHO AND prohibit_login=0"; echo blocked ;;
unblock) q "UPDATE user SET prohibit_login=0 WHERE $WHO AND prohibit_login=1"; echo open ;;
esac
`

// giteaBlock runs the script as Gitea's git user, so gitea.db keeps its owner.
func giteaBlock(ctx context.Context, container, mode, username, email string) (string, error) {
	out, err := execIn(ctx, container, "git", "", "sh", "-c", giteaBlockScript, "sh", mode, username, email)
	if err != nil {
		return "", fmt.Errorf("appsso: gitea %s: %w", mode, err)
	}
	return strings.TrimSpace(out), nil
}

// SetGiteaLoginBlocked sets or clears prohibit_login on the Gitea account
// linked to the person. It does nothing, without error, when the person
// has no Gitea account yet (Authentik sign-in already follows their People
// access). container is Gitea's app container.
func SetGiteaLoginBlocked(ctx context.Context, container, username, email string, blocked bool) error {
	mode := "unblock"
	if blocked {
		mode = "block"
	}
	_, err := giteaBlock(ctx, container, mode, username, email)
	return err
}

// GiteaLoginState reports GiteaNoAccount, GiteaBlocked or GiteaOpen for the
// person's linked Gitea account.
func GiteaLoginState(ctx context.Context, container, username, email string) (string, error) {
	out, err := giteaBlock(ctx, container, "state", username, email)
	if err != nil {
		return "", err
	}
	switch out {
	case GiteaNoAccount, GiteaBlocked, GiteaOpen:
		return out, nil
	}
	return "", fmt.Errorf("appsso: gitea state: unexpected answer %q", out)
}
