# Run the server: updates, backups, alerts

For the server set up with [server-setup.md](server-setup.md). Log in with SSH, then use `rovo`. As the
user `rovo` instead of root, type `sudo rovo`.

| I want to | Command |
|---|---|
| see if all is well | `rovo status` |
| install the newest version | `rovo deploy` |
| go back to the version before | `rovo rollback` |
| look at the logs | `rovo logs api` (also `worker`, `caddy`, `postgis`, `minio`) |
| back up now | `rovo backup` |
| see every command | `rovo help` |

## Update

```bash
rovo deploy
```

It backs up the database, starts the newest version from `main`, and tests every site. The site is away
for up to a minute, so avoid lunch and dinner. If the test fails, the old version is started again and you
get an alert.

To install one certain version: `rovo deploy sha-<commit>`.

After changing `/etc/rovo/rovo.env`, run `rovo restart`. After an update to the scripts or timers
themselves, run `/opt/rovo/scripts/server-bootstrap.sh` again; it is safe.

Security updates for Ubuntu install themselves, and the server restarts at 04:30 when one needs it. Once a
month, update the rest at a quiet time: `apt-get update && apt-get upgrade`.

## Roll back

```bash
rovo rollback
```

Orders and accounts are kept: only the program goes back, never the database. That works because each
version can use the database of the next one ([rollback.md](rollback.md)). Going back more than one
version: `rovo deploy sha-<commit>`.

## Backups

| When | What |
|---|---|
| Every night at 03:00 | Database, photos, KYC files and settings, encrypted, to the off-site storage. Kept: 7 days, 4 weeks, 6 months |
| Before every deploy | Database only, on the server. Kept: 3 days |
| Every Monday at 05:15 | The newest off-site backup is downloaded, restored into a throwaway database and compared |

A failure sends an alert, and so does a missing backup after 26 hours. At worst you lose what happened
since the last 03:00.

The server holds the key to its own backups, so someone who takes over the server can delete them.
Versioning on the bucket protects against that; keep the bucket's own login off the server.

### Bring back old data

**This replaces everything on the server.** All orders since the backup are lost, so use it only when the
data itself is damaged. For a bad version, roll back instead.

```bash
rovo restore            # the newest backup
rovo restore 1a2b3c4d   # one from the list that it shows
```

It asks for the domain name, downloads and checks the backup, and only then stops the site. The data that
was there is kept in `/var/backups/rovo/before-restore` until the next restore, so you can go back:

```bash
rovo restore undo
```

If a restore fails half-way, it says that the site is down and what to type. Until one of the two commands
has worked, nightly backups refuse to run, so a half-restored database never becomes the newest backup.

Accounts that were deleted after the backup come back; delete them again.

### A new server

When the old server is gone:

1. Do steps 1 to 5 of [server-setup.md](server-setup.md). In `/etc/rovo/rovo.env`, fill in the
   `ROVO_BACKUP_*` lines, with **the old backup password** from your password manager.
2. Get the old settings, which hold the old keys:

   ```bash
   source /opt/rovo/scripts/server-lib.sh
   mkdir -p /root/old
   restic_run --mount /root/old:/restore -- restore latest --host rovo --tag nightly --include /etc/rovo --target /restore
   install -m 600 /root/old/etc/rovo/rovo.env /etc/rovo/rovo.env
   rm -r /root/old
   ```

3. `rovo check`, `rovo deploy`, `rovo restore`.
4. Point the DNS records to the new address. Expect one to two hours in all.

## Alerts

The server checks itself every minute. An alert comes once, again every 6 hours while the problem lasts,
and `OK again` when it is over.

| Alert | What to do |
|---|---|
| `orders-not-accepted` | Call the restaurant now. Orders are normally cancelled after 3 minutes without an answer |
| `orders-without-rider` | Assign a rider in the admin app |
| `orders-open-too-long` | Call the rider and the restaurant, then close or cancel the order in the admin app |
| `container-...` | `rovo logs <name>`, then `rovo restart` |
| `website` | If all containers are fine: DNS, or the provider's firewall |
| `certificate` | `rovo logs caddy`. Usually DNS was changed or port 80 is closed |
| `disk` | `du -xh / \| sort -h \| tail -30`, or a bigger disk. At 100% rovo stops |
| `memory` | `docker stats --no-stream`. If it comes back, take a server with 8 GB |
| `database`, `jobs-late` | `rovo logs postgis`, `rovo logs worker`, then `rovo restart` |
| `jobs-failed` | `rovo logs worker`. Often WhatsApp refused messages: token expired, or a template not approved |
| `backup`, `BACKUP FAILED` | `journalctl -u rovo-backup -n 50`, fix, `rovo backup`. Do not leave it for the next night |
| `restore-check`, `RESTORE CHECK FAILED` | Treat it as "there is no backup": `journalctl -u rovo-restore-check -n 80` |
| `Deploy ... FAILED` | The old version is running. Send the output to a developer |

### Checks from outside

A server that is down cannot send alerts, so set up both:

1. **Heartbeat.** Create a check at healthchecks.io (or similar), period 1 minute, grace 5 minutes, and put
   its address in `ROVO_ALERT_HEARTBEAT_URL`. It tells you when the server goes silent.
2. **Uptime.** At UptimeRobot (or similar), watch `https://app.example.in/healthz` and
   `https://restaurant.example.in/healthz` every 5 minutes, from India if you can choose. It also notices
   DNS and certificate problems.

## When something is wrong

1. `rovo status`: which line says `FAIL`?
2. `rovo logs <that part>`: read the last lines before the problem.
3. Right after an update: `rovo rollback`.
4. Otherwise: `rovo restart`.

Someone got in, or a key leaked: [incident.md](incident.md). Indian law (CERT-In) wants a report **within 6
hours**. Do not delete the server, because its logs are the evidence; they are kept for 180 days.

## What is where

| Path | What |
|---|---|
| `/etc/rovo/rovo.env` | All settings and keys. Only root can read it |
| `/opt/rovo` | The scripts, always at the version that is running. Do not edit |
| `/var/backups/rovo` | Backup copies on the server |
| `/var/lib/rovo` | Current and previous version, state of the alerts |

Only ports 80, 443 and SSH are open. The database and the photo store cannot be reached from outside.
