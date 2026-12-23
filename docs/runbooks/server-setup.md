# Set up the server and deploy for the first time

For the owner, without assuming server experience. It takes about an hour, plus waiting for DNS. Have
the [owner checklist](owner-checklist.md) ready.

Lines in grey boxes are typed into a terminal (on a Mac: the *Terminal* app). Replace `example.in`
with your domain and `203.0.113.7` with your server's address.

## 1. Order the server

Ubuntu **24.04** LTS, **2 vCPU, 4 GB memory, 80 GB SSD, x86-64**, in India, with your SSH key.

Why this size: rovo's programs are limited to 2.5 GB together, and Linux, the disk cache and the
nightly backup need the rest. 2 GB is too little. Photos are stored twice (live and in the backup
copy), hence the disk. ARM servers do not work, because the map database has no ARM version.

If the provider has its own firewall, open ports 22, 80 and 443 there.

## 2. Log in

```bash
ssh root@203.0.113.7
```

Some providers use another name, e.g. `ubuntu@`. Then type `sudo -i` first.

If it asks for a password, your key is not on the server yet. On your own computer, run
`ssh-copy-id root@203.0.113.7` and log in again. Continue when no password is asked.

## 3. Prepare the server

```bash
apt-get update && apt-get install -y git
git clone https://github.com/storetmobiles2-code/rovo.git /opt/rovo
/opt/rovo/scripts/server-bootstrap.sh
```

This installs Docker, the firewall, automatic security updates, SSH with keys only, and the timers for
backups and alerts. You can run it again at any time.

**At the end it asks you to confirm SSH.** Leave the window open, open a *second* terminal window, log in
as in step 2, and run:

```bash
rovo confirm-ssh
```

If the second login does not work, wait 15 minutes: the old settings come back by themselves.

## 4. Point the domain to the server

At your registrar, add these DNS records, each with the server's IPv4 address:

| Type | Name |
|---|---|
| A | `@` (the domain itself) |
| A | `www`, `app`, `restaurant`, `rider`, `admin`, `api`, `uploads` (one record each) |

- **Do not add AAAA (IPv6) records.** Over IPv6 the server cannot tell visitors apart, so one attacker
  could lock everybody out of signing in.
- With Cloudflare DNS, set each record to *DNS only* (grey cloud).

- **Everything under this domain must use HTTPS from now on.** The site, including `example.in` itself,
  tells browsers to open the domain and *all* its subdomains only over HTTPS, and they remember that for
  two years (HSTS with `includeSubDomains`). A shop, blog or mail page on `something.example.in` without
  HTTPS stops working for everyone who has visited rovo. If that is a problem, use a separate domain.

It can take an hour until the records work everywhere.

## 5. Fill in the settings

```bash
rovo init
nano /etc/rovo/rovo.env
```

`rovo init` writes all secret keys itself. Fill in the empty lines from the checklist. In `nano`, save
with Ctrl-O and Enter, and leave with Ctrl-X. Then:

1. Copy `ROVO_BACKUP_PASSWORD` into your password manager. Do it now.
2. Run `rovo check` and fix every line marked `FAIL`.
3. Fill in the company details ([legal-pages.md](legal-pages.md)). An empty one shows as "Not published
   yet" on the legal and help pages. You can add them later, followed by `rovo restart`.
4. Run `rovo alert-test` and look at your phone or mailbox.

## 6. Make the images available (once)

GitHub builds rovo after every change (the *images* workflow). New packages can start out private. On
GitHub, open the organisation's **Packages**, and for `rovo/backend` and `rovo/web` choose *Package
settings → Change visibility → Public*. They hold the same code as the public repository and no keys.

## 7. Deploy

```bash
rovo deploy
```

This fetches the newest version, starts it, waits for the certificates and tests every site. It ends with
`is live at https://app.example.in`. If not, the lines above it say why; see
[server-operations.md](server-operations.md#when-something-is-wrong).

## 8. First backup and first login

```bash
rovo backup
rovo restore-check
rovo admin you@example.in "Your Name"
```

Go on only when both backup commands end with `ok`. The last command emails you a link to set your
password and your authenticator app; it works once.

## 9. Set up the business

A new server is empty: no city, restaurants or fees, and the demo data is refused on purpose. In
`https://admin.example.in`, create the city, its zone and localities, then the restaurants and riders.

> **Not possible yet:** delivery and platform fees (`fee_configs`) can only be loaded with the demo data
> today. The admin screen for them has to be finished before the first real order.

## 10. Before you tell customers

- [ ] `https://app.example.in/legal/contact` shows no "Not published yet", and the legal texts are approved
      ([legal-pages.md](legal-pages.md)).
- [ ] Place an order with your own phone, and take it through accept, ready, picked up and delivered.
- [ ] Upload a menu photo in the restaurant app and a document in the rider app.
- [ ] The outside uptime check and the heartbeat are both green.
- [ ] `rovo status` shows only `ok`.
- [ ] Restart the server once (`reboot`), and see everything come back within three minutes.
- [ ] `https://www.ssllabs.com/ssltest/` gives `app.example.in` an A.
