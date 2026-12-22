# Automatic Monitors and Alert Subscriptions

## Status

Accepted

Accepted by the owner on 2026-12-22, with the choices recorded under "Owner
decisions". Amends ADR-055 §6 (what
Homestead does inside Uptime Kuma). ADR-061 is unchanged: Kuma is never
published.

## Context

Uptime Kuma is installed empty: no monitors and no notifications. Only the
owner and administrators can open it, and its own login is off, so other
people cannot be given alerts inside it. Homestead already knows what is
installed, each app's addresses, and who may open what.

Checked on 2026-12-22 against Uptime Kuma 2.5.13:

- With its login off, a script inside the container is signed in to Kuma's own
  socket API at once. It created a group, HTTP and push monitors and a tag,
  edited one and deleted one, in about 0.1 s in total, with no restart and no
  database write.
- A second run found the monitors again by tag and read their latest state.
- On shangrila, Kuma reached the apps by their edge upstream (Mealie), and the
  public addresses of the dashboard, Immich and Authentik. It cannot resolve
  `.local` names.

## Owner decisions (2026-12-22)

1. Delivery: browser push, email, and a self-hosted ntfy.
2. Subscribing: people choose for the apps they can open, and the owner can
   also turn alerts on or off for them.
3. Monitored: installed apps, the dashboard, sign-in, public addresses, server
   health, and every container on the host.

## Decision

### 1. Homestead reads Kuma; Kuma does not call Homestead

Once a minute the daemon runs one pinned script in Kuma's container. It
applies monitor changes, passes in the states Homestead measured itself, and
returns the state of every monitor. Homestead compares that with the state it
stored and creates alert events from the differences.

A webhook from Kuma was rejected. It needs an endpoint other containers can
reach, a secret stored in Kuma, and it loses events while the daemon restarts.
Reading also reveals when Kuma itself is down. The cost is up to a minute of
extra delay.

The script uses Kuma's API, not its database, and checks the version it runs
against. An unverified version still gets a read. Changes wait, and Doctor
says so, so a Kuma update never silences alerts.

### 2. Managed monitors

- Every monitor Homestead makes has the tag `homestead` with a stable key, for
  example `app:immich`, `public:immich` or `container:n8n`. Monitors without
  the tag are never changed or deleted. The tag also holds the monitor's own
  ID, so a clone the owner makes stays the owner's (S567).
- On a managed monitor Homestead keeps the name, type, target and group. The
  owner's changes to interval, retries and pause are kept.
- Per app: one HTTP monitor on the edge upstream, and one on the public
  address if it is published. Plus the dashboard and Authentik.
- An app is down after three failed checks a minute apart, and an alert is
  raised when two runs of the daemon in a row see the new state (S568).
- Installing, publishing, unpublishing and removing apps updates the set on
  the next run.
- While a Homestead operation changes an app, its alerts are held. They are
  sent if the app is still down two minutes after the operation ends.

### 3. Containers and server health

Homestead measures these and reports them to Kuma push monitors. Kuma gets no
Docker socket, which would be close to root on the host.

- Containers outside Homestead get a monitor once they have run for ten
  minutes, so builds and short jobs get none. One that was already stopped is
  not reported. A removed container loses its monitor.
- Health is five monitors: app containers, disk space, backups, certificates
  and Doctor's failed checks. Warnings in Doctor do not alert.
- A health alert says "needs attention" and "is fine again", not down and up.
- These alerts, and those from monitors the owner made in Kuma, go to the
  owner only.

### 4. Subscriptions

- A subscription is a person and an app. The owner starts with everything on;
  everyone else starts with everything off.
- A person can turn alerts on only for apps they can open. The owner can turn
  them on or off for a person within the same limit. The last change wins.
- Access is checked again at the moment of sending, so losing an app or being
  disabled ends its alerts.
- An alert to a person has the app's title, the time, and one of: down, not
  reachable from outside the home (the app runs, its public address does not
  answer), or back up. It
  never has the target address, the error text or a container name.

### 5. Delivery

Each person turns on the ways they want and can send themselves a test. Alerts
raised in one run are sent as one message. A failed send is retried for an
hour, then shown to the owner. Deliveries are audited without message text or
addresses.

- **Browser push.** The signing key is sealed like other secrets. The browser
  hands Homestead an address to post to, so only the known push services are
  accepted. It needs an address the browser trusts: the public name, or the
  local name on a device that trusts Homestead's certificate. iPhones need the
  page on the Home Screen. A browser that ended its subscription is removed.
  Messages are encrypted for the browser, so its push service sees only when
  one is sent, not its text (S569).
- **Email.** The owner enters one SMTP server. The password is sealed and TLS
  is required. People without an address cannot turn it on. Homestead signs in
  before it saves the server, and asks for the password again when the server
  or the account changes, so a stored password never goes to another host. A
  person's alerts go to the address the owner keeps for them, read when the
  message is sent; the owner enters their own. The mail provider can read the
  text, which is why it holds only titles, states and times (S571).
- **ntfy.** A catalog package with sign-in required and one read-only topic
  per person. It is local until the owner publishes it through the normal
  previewed plan. Its own accounts are the sign-in, because the phone app
  cannot sign in through a browser. Nobody can sign up; Homestead makes one
  account per person and deletes it when they turn ntfy off or are removed.
  Messages stay in memory. Instant delivery on iPhones relays a message ID and
  a hash of the topic's address, not the text, through ntfy.sh. Homestead sends
  that itself, and only if the owner turns it on (S572).

### 6. Turning it on

A previewed plan lists the monitors to add, then applies them. After that the
set follows the approved rules without another approval. Dashboard, CLI and API
offer the same actions (ADR-004). Turning it off removes only managed
monitors.

## Consequences

- No alert can leave when the server is off or the internet is down. That
  needs a check from outside the home and is not part of this decision.
- If sign-in for Kuma is turned off, its API needs a login and syncing stops.
  Doctor reports it.
- Kuma's own notification settings stay free for the owner to use.
- `.local` name lookup is not monitored, because Kuma cannot resolve it.
- Each verified Kuma version must be re-checked when the catalog moves.

## Slices

| Slice | Result |
|---|---|
| S566 | Kuma's sign-in script accepts 2.5.13, and passes when nothing would change |
| S567 | Monitors for apps, dashboard, sign-in and public addresses, kept in sync |
| S568 | Alert events, subscriptions and the owner's per-person control |
| S569 | Browser push, the first complete path from outage to phone |
| S570 | Server health and all containers |
| S571 | Email |
| S572 | ntfy package and delivery |

Each slice is one commit with tests, docs and `docs/PARITY.md` rows.
