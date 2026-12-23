# Legal, contact and help pages

> **The texts are drafts.** They describe what the software does today and follow the planning
> documents (doc 01 §12, doc 19 §8). No lawyer has read them. Do not open the service to the
> public, or give these addresses to Google or Apple, until a lawyer has approved the English text
> and a native speaker has approved the Telugu text.

## Where things are

| Page | Address on the customer site | Text |
|---|---|---|
| Privacy policy | `/legal/privacy` | `privacy` in `web/packages/i18n/locales/{en,te}/legal.json` |
| Terms of use | `/legal/terms` | `terms` in the same files |
| Cancellation and refund policy | `/legal/refunds` | `refunds` |
| Company details and complaints | `/legal/contact` | `contact` |
| Help | `/help`, `/orders/<id>/help` | `faq` in `account.json` |

When a text changes, change its date in `web/apps/customer/src/legal/screen.tsx`. The restaurant and
rider apps link to the same pages.

## Company details come from configuration

The pages never contain a made-up number. Each value is a `ROVO_*` variable, served by
`GET /api/v1/config/client`. An empty value shows as "Not published yet" and the server logs a
warning at start-up outside dev and test. A value with the wrong shape (for example a 13-digit
FSSAI number) stops the server from starting.

Fill in all of these before launch:

- [ ] `ROVO_LEGAL_NAME`: legal name of the business
- [ ] `ROVO_LEGAL_ADDRESS`: registered address
- [ ] `ROVO_LEGAL_GSTIN`: GSTIN
- [ ] `ROVO_LEGAL_FSSAI`: rovo's own 14-digit FSSAI licence number (not a restaurant's)
- [ ] `ROVO_LEGAL_CIN`: only if the business is a registered company
- [ ] `ROVO_SUPPORT_PHONE`: customer care number, for example `+91` and ten digits
- [ ] `ROVO_SUPPORT_WHATSAPP`: number customers can message (optional, recommended)
- [ ] `ROVO_SUPPORT_EMAIL`: customer care email
- [ ] `ROVO_SUPPORT_HOURS`: optional free text
- [ ] `ROVO_GRIEVANCE_NAME`, `ROVO_GRIEVANCE_DESIGNATION`, `ROVO_GRIEVANCE_PHONE`, `ROVO_GRIEVANCE_EMAIL`
- [ ] `ROVO_CUSTOMER_BASE_URL`: the partner apps build their links to these pages from it
- [ ] The deployment passes all of these to the API container
- [ ] The start-up log has no "company details required" warning

The number that sends login codes is a WhatsApp Business API number. Unless somebody reads its
inbox, do not use it as `ROVO_SUPPORT_WHATSAPP`.

## Points for the lawyer

Each of these is a promise or a claim that the draft makes:

1. Retention: orders and bills up to 8 years; logs at least 180 days; security records at least one
   year; documents of approved partners up to 8 years after the relationship ends. Automatic
   deletion at the end of these periods is not built yet.
2. Complaints: confirmed within 48 hours, answered within one month. Somebody has to do this by
   hand; there is no ticket system.
3. Refunds are paid by hand to a UPI ID or bank account, started within 24 hours of the decision.
4. Cancelling is free until the restaurant accepts and for 60 seconds after placing. After that the
   customer must contact customer care. The draft names no cancellation charge.
5. Some processors may handle data outside India (WhatsApp by Meta, the Cloudflare bot check, the
   map provider). The hosting location is not named, because it has not been chosen here.
6. The service is for people aged 18 and over. The app does not check age.
7. The terms call the restaurant the seller of the food. They say nothing about liability limits,
   courts or arbitration.
8. The privacy policy covers delivery partners' location, identity documents and cash records.
   The rider and restaurant agreements are separate texts and are not part of these pages.
9. The policy lists the right to nominate another person and to get a summary of the data. Both are
   handled by hand through customer care.
