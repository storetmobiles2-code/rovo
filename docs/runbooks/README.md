# rovo runbooks

Operational runbooks for running rovo. They assume the Phase-2 deployment target
(the production-like Docker Compose stack, ADR-P2-003); where cloud (AWS ECS/RDS)
differs, the AWS step is noted. The full DR runbooks (region failover, account
compromise) live in `docs/planning/23-backup-disaster-recovery.md` §8.

| Runbook | When |
|---|---|
| [owner-checklist.md](owner-checklist.md) | Accounts and values only the owner can provide |
| [server-setup.md](server-setup.md) | Setting up the real server and deploying for the first time |
| [server-operations.md](server-operations.md) | Running the real server: updates, rollback, backups, alerts |
| [deploy.md](deploy.md) | Shipping a release to the stack |
| [rollback.md](rollback.md) | Backing out a bad release |
| [backup-restore.md](backup-restore.md) | Taking and restoring database backups |
| [incident.md](incident.md) | Responding to a page/alert (one section per alert id) |
| [whatsapp-templates.md](whatsapp-templates.md) | Setting up the WhatsApp templates for login codes and order alerts |
| [legal-pages.md](legal-pages.md) | Filling in company details and approving the legal, contact and help pages before launch |

**On-call quick reference**

- Stack control: `make prod-up` / `make prod-down` / `make prod-logs`
- Health: `make smoke` (every host's `/healthz` through the edge, headers, CORS),
  or `GET /healthz` / `/readyz` on the internal port `:9090` inside the stack
- Dashboards: Grafana (`make prod-obs-up` → <http://localhost:3000>), Prometheus
  <http://localhost:9091>
- Alert definitions: `deploy/observability/prometheus/rules/alerts.yml`
- Severity: **P1** pages on-call, **P2** on-call (business-hours ops for business
  alerts), **P3** email.
