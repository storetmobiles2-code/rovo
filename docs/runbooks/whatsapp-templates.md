# WhatsApp templates

Login codes and order alerts go by WhatsApp at launch (doc 34 §1). WhatsApp only sends approved
templates, so every message rovo sends is listed here. Submit each one in WhatsApp Manager for the
separate rovo number on the existing Meta app, in English (`en`) and Telugu (`te`), with the
**exact name** below. The server fills `{{1}}`, `{{2}}`, ... in the order shown.

The Telugu texts are drafts and need a check by a native speaker before they are submitted.

## Settings

| Variable | Value |
|---|---|
| `ROVO_OTP_PRIMARY` | `whatsapp` |
| `ROVO_WHATSAPP_PROVIDER` | `cloud` (`fake` writes to the test outbox; not allowed in prod) |
| `ROVO_WHATSAPP_PHONE_NUMBER_ID` | The rovo number's id from WhatsApp Manager |
| `ROVO_WHATSAPP_ACCESS_TOKEN` | A system user token with `whatsapp_business_messaging` (keep it in the secret store) |
| `ROVO_WHATSAPP_LOGIN_TEMPLATE` | `rovo_login_code` |
| `ROVO_WHATSAPP_LOGIN_LANG` | `en` |
| `ROVO_WHATSAPP_ALERTS` | `true`; `false` stops order alerts and leaves login codes on |

## Templates

### rovo_login_code (Authentication)

Meta writes the text of authentication templates. Choose **Copy code**, add the security
recommendation and an expiry of **5 minutes** (the code's lifetime, doc 12 §2.2).

- `{{1}}`: the 6-digit code (the server also puts it on the copy-code button).

### rovo_login_paused (Utility)

- en: `Sign-in to rovo is paused after too many wrong codes. You can try again after {{1}}. If this wasn't you, no action is needed; your account is safe.`
- te: `చాలా తప్పు కోడ్‌ల తర్వాత rovo లోకి సైన్ ఇన్ ఆపివేయబడింది. {{1}} తర్వాత మళ్ళీ ప్రయత్నించండి. ఇది మీరు కాకపోతే, ఏమీ చేయనవసరం లేదు; మీ ఖాతా సురక్షితంగా ఉంది.`
- `{{1}}`: time sign-in opens again, e.g. `3:45 PM` (IST).

### rovo_new_order (Utility, to the restaurant)

- en: `New rovo order {{1}}: {{2}} items, ₹{{3}}, cash on delivery. Please open the rovo partner app to accept it.`
- te: `కొత్త rovo ఆర్డర్ {{1}}: {{2}} ఐటమ్‌లు, ₹{{3}}, క్యాష్ ఆన్ డెలివరీ. అంగీకరించడానికి rovo పార్టనర్ యాప్ తెరవండి.`
- `{{1}}` order code, `{{2}}` item count, `{{3}}` order total in rupees.

### rovo_order_cancelled_shop (Utility, to the restaurant)

- en: `rovo order {{1}} has been cancelled. Please do not prepare it.`
- te: `rovo ఆర్డర్ {{1}} రద్దు అయింది. దయచేసి దాన్ని తయారు చేయవద్దు.`
- `{{1}}` order code.

### rovo_order_accepted (Utility, to the customer)

- en: `Hi {{1}}, {{2}} has accepted your rovo order {{3}}. It should be ready in about {{4}} minutes.`
- te: `హాయ్ {{1}}, {{2}} మీ rovo ఆర్డర్ {{3}} ను అంగీకరించింది. సుమారు {{4}} నిమిషాల్లో సిద్ధమవుతుంది.`
- `{{1}}` customer's first name, `{{2}}` restaurant, `{{3}}` order code, `{{4}}` preparation minutes.

### rovo_order_on_the_way_cod (Utility, to the customer)

- en: `Hi {{1}}, your rovo order {{2}} is on the way. Please keep ₹{{3}} ready to pay in cash.`
- te: `హాయ్ {{1}}, మీ rovo ఆర్డర్ {{2}} దారిలో ఉంది. దయచేసి నగదుగా చెల్లించడానికి ₹{{3}} సిద్ధంగా ఉంచండి.`
- `{{1}}` first name, `{{2}}` order code, `{{3}}` amount to pay.

### rovo_order_on_the_way (Utility, to the customer; for online payment after launch)

- en: `Hi {{1}}, your rovo order {{2}} is on the way.`
- te: `హాయ్ {{1}}, మీ rovo ఆర్డర్ {{2}} దారిలో ఉంది.`

### rovo_order_delivered (Utility, to the customer)

- en: `Hi {{1}}, your rovo order {{2}} has been delivered. Enjoy your meal!`
- te: `హాయ్ {{1}}, మీ rovo ఆర్డర్ {{2}} డెలివరీ అయింది. మీ భోజనాన్ని ఆస్వాదించండి!`

### rovo_order_cancelled (Utility, to the customer)

- en: `Hi {{1}}, your rovo order {{2}} from {{3}} has been cancelled. You have not been charged.`
- te: `హాయ్ {{1}}, {{3}} నుండి మీ rovo ఆర్డర్ {{2}} రద్దు అయింది. మీ నుండి ఎలాంటి డబ్బు తీసుకోలేదు.`
- Sent when the restaurant turns the order away or ops or the system cancel it, never when the customer cancels.

## Who gets what

| Event | Restaurant | Customer |
|---|---|---|
| Order placed | `rovo_new_order` | |
| Accepted | | `rovo_order_accepted` |
| Picked up | | `rovo_order_on_the_way_cod` (cash) |
| Delivered | | `rovo_order_delivered` |
| Rejected | | `rovo_order_cancelled` |
| Cancelled | `rovo_order_cancelled_shop` (unless the restaurant cancelled, or the rider already had the food) | `rovo_order_cancelled` (unless the customer cancelled) |
| Could not be delivered | | `rovo_order_cancelled` |

Restaurant messages go to the outlet's phone number; customer messages go to the number they
signed in with, in their app language. Each message is kept in `outbound_messages`; the admin
order view lists them, and a message the provider refuses stays `FAILED` with the reason.
