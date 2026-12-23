# Owner checklist: what only you can provide

Everything here needs your name, your payment or your decision. Work from the top; the first three
take the longest. Put the values straight into `/etc/rovo/rovo.env` on the server
([server-setup.md](server-setup.md), step 5). Do not send them by chat or email, and do not put them
in GitHub.

## Accounts and values

| ✓ | What | How to get it | Where it goes |
|---|---|---|---|
| ☐ | **WhatsApp number and templates** | A number used only for rovo, on your Meta app, with the business verified and the templates in [whatsapp-templates.md](whatsapp-templates.md) approved | `ROVO_WHATSAPP_PHONE_NUMBER_ID`, `ROVO_WHATSAPP_ACCESS_TOKEN` (a *system user* token that does not expire) |
| ☐ | **Company details** for the legal and help pages | Legal name and address, GSTIN, rovo's own FSSAI licence number, customer care phone and email, and the person who answers complaints. The full list and the points for your lawyer: [legal-pages.md](legal-pages.md) | `ROVO_LEGAL_*`, `ROVO_SUPPORT_*`, `ROVO_GRIEVANCE_*` |
| ☐ | **Domain name** | Any registrar; you must be able to edit its DNS records | `ROVO_DOMAIN` |
| ☐ | **Server** | A cloud server in India: **Ubuntu 24.04, 2 vCPU, 4 GB memory, 80 GB SSD, x86-64 (Intel or AMD, not ARM)**, with a fixed IPv4 address. Turn on the provider's own snapshots if it has them | You log in to it with your SSH key |
| ☐ | **SSH key** | On your own computer: `ssh-keygen -t ed25519`. Give the provider the `.pub` file when you order the server | The key file stays with you; keep a second copy safe |
| ☐ | **Turnstile** (bot check at sign-in) | Free Cloudflare account → Turnstile → add your domain | `ROVO_TURNSTILE_SITE_KEY`, `ROVO_TURNSTILE_SECRET_KEY` |
| ☐ | **Sending email** | Any mailbox that allows SMTP on port 587, e.g. Gmail with an *app password* | `ROVO_SMTP_ADDR`, `_FROM`, `_USERNAME`, `_PASSWORD` |
| ☐ | **Backup storage** | A private S3 bucket at a **different company** than the server, in India (backups hold personal data). Turn on versioning, and make a key that can use only this bucket | `ROVO_BACKUP_REPOSITORY`, `ROVO_BACKUP_S3_*` |
| ☐ | **Alerts** | At least one: a Telegram bot (`@BotFather`) and its chat, a Slack or Discord webhook, or your email address | `ROVO_ALERT_*` |
| ☐ | **"Server is down" alert** | A free account at a service such as healthchecks.io (one check, every minute) | `ROVO_ALERT_HEARTBEAT_URL` |
| ☐ | **Outside uptime check** | A free account at a service such as UptimeRobot: watch `https://app.<domain>/healthz` | Nothing on the server |

## Keep in your password manager

- ☐ `ROVO_BACKUP_PASSWORD`. **Without it no backup can be read**, and it is lost with the server.
- ☐ The address and keys of the backup storage.
- ☐ The logins of the domain, the server provider, Meta, Cloudflare and the backup storage, each with
  two-step sign-in. Someone who gets into one of them can take over rovo.

## Decisions

- ☐ Is the domain used for anything else, or will it be? Every address under it must use HTTPS for two
  years after the first visit ([why](server-setup.md#4-point-the-domain-to-the-server)).
- ☐ Who gets the alerts, and who answers between 10 at night and 8 in the morning?
- ☐ Should the admin site open only from your office? Then set `ROVO_ADMIN_ALLOWED_IPS`.
- ☐ Who else may log in to the server? Each person needs their own SSH key.

The licences, contracts and people the launch needs are in
[34 — Launch plan §4](../planning/34-launch-plan-2027-01-31.md).
