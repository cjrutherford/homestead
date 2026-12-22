# Troubleshooting

## Start with Doctor

Open **Doctor** in the dashboard, or run this on the appliance:

```
homesteadctl doctor --live
```

Doctor groups every check by area (System, Storage, Network, Certificates, Tunnel, Sign-in, Apps), puts problems first, and says what each one means and what to do. **Check again** also asks the tunnel, Authentik and your apps. Doctor only reads and explains. It changes nothing.

## Common warnings

| You see | What it means | What to do |
|---|---|---|
| The recovery key has not been acknowledged | You never exported it, or you rotated it | Export or rotate it on **Backups**, store it offline, then acknowledge. See [Storage and backups](storage-backups.md). |
| An app's container is stopped | It was stopped outside Homestead | Start the stack, or reinstall; Doctor names the app. |
| A public name has a plan problem | A tunnel entry or DNS record does not match what Homestead recorded | Review the plan on **Tunnel** and approve it again. |
| `homestead.local` does not resolve | The device has no mDNS, or something else holds UDP 5353 | Use `homestead.lan` with a hosts or DNS entry, or `ssh -L`. |
| Certificate warning on every visit | The device does not trust the appliance root | Download it from the **Trust** page and install it on that device. |
| Public name gives a TLS handshake error | Cloudflare has no certificate for a name more than one level deep | Use a one-level name or order Advanced Certificate Manager. |
| Public dashboard: Authentik refuses the redirect | Sign-in was not re-planned after the tunnel | Re-run the Sign-in plan and approve it. |
| An app keeps jumping to a public name that no longer works | The browser cached a permanent redirect (308) from before S503 | Clear the site's cached data once, or use a private window; redirects are temporary now. |
| An app asks for setup you did not expect | Its post-install setup stopped | Open the app's card, read why, then resume or skip. |
| Monitoring says Uptime Kuma asks for its own login | Homestead can manage the monitors only while Homestead sign-in protects Uptime Kuma | Open Uptime Kuma's card, plan its sign-in and approve it. |
| Monitoring says changes wait for a Homestead update | Uptime Kuma runs a version Homestead has not been checked with | Nothing is lost: existing monitors keep working. New apps get theirs after a Homestead update. |
| An alert says disk space, a backup, certificate renewal, an app container or the system check needs attention | Homestead measured a problem on the server | Open **Monitoring** to read what is wrong, then **Doctor** for the fix. |
| Homestead does not save the mail server | It signs in first, and that failed; the reason is on the page | Check the name, port and account. The server must offer TLS with a certificate that is valid for its name. |
| Alert emails do not arrive | The mail server accepted them and a filter took them, or it refuses the address | Send a test under **Alerts** on the apps page. If it says sent, look in the spam folder; if not, it says why. |
| The ntfy app shows no alerts | The phone cannot reach ntfy, or its login was replaced | Send a test under **Alerts** on the apps page. If it says sent, check the server address in the ntfy app: the local one works only at home, on a phone that trusts Homestead's certificate. After ntfy is published, or to get a new login, choose **Make a new ntfy password** and enter everything again. |
| Alerts come late on an iPhone | iPhones wake the ntfy app only through ntfy.sh | Turn on **Wake iPhones through ntfy.sh** on the Monitoring page. |
| A container you removed still shows, or a new one is missing on Monitoring | The list follows once a minute, and a new container gets a monitor after ten minutes | Wait, then refresh the page. |
| A drift notice on an app | Someone edited its Compose files by hand | Open **Drift** and accept or restore. |

## Known limits

- **An app's sign-in fails for the owner with a session or token error.** Fixed in S496 and S499: every app now gets a token with only its own groups (the owner holds the groups of every app, which used to overflow FreshRSS's session store). If you still see it after an update, plan and apply that app's sign-in again (`homesteadctl apps sign-in plan <app>`, then `apply`) so Authentik gets the new claim mapping; the plan lists it.
- **Komga: a person without access sees nothing happen.** Komga's "Sign in with Authentik" button opens Authentik in a popup window. A person who has not been granted Komga is refused there, with Authentik's "Permission denied" page, while Komga's own login page stays as it was. Look for the popup (it can sit behind the main window). Komga has no way to show the refusal on its own page. Grant the person on the People page if they should have access.
- **Craft apps do not keep your work.** See [Apps and the catalog](apps.md).
- **The public Authentik login has no Forgot password link.** Ask the owner to reset it from People.

The full list of known gaps is `docs/DEFERRED.md` in the Homestead source.

## If you are locked out

- Authentik is down or unreachable: use your local password on your home network.
- You forgot the owner password: `sudo homesteadctl admin recover` on the appliance.
- The daemon: `systemctl status homestead-server` and `journalctl -u homestead-server`.
- The tunnel connector: `systemctl status homestead-tunnel`.
