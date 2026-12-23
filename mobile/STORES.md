# Putting rovo on Google Play and the App Store

This is the list of steps only the owner can take (accounts, payments, store forms), with what
each one costs. The code side is in `README.md`.

## Which apps go where

| App | Who uses it | Google Play | Apple App Store |
|---|---|---|---|
| **rovo** | customers | Public listing | Public listing |
| **rovo Partner** | restaurants | Closed or internal testing track (only invited restaurant phones), or the APK installed directly | Not needed (restaurants are Android-first, doc 18) |
| **rovo Rider** | riders | Same as rovo Partner | Not needed |

Keeping the partner apps off the public stores means no store review for them and no waiting:
you add each restaurant's or rider's Google account as a tester and they install from Play.

## Costs

| What | Cost | When |
|---|---|---|
| Google Play developer account | **US$25 once** | Before the first upload |
| Apple Developer Program | **US$99 every year** | Only for the iPhone customer app |
| D-U-N-S number (for an organisation account on either store) | Free | Optional; can take days to weeks |
| GitHub builds | Free (public repository) | Every change |
| Building and signing the apps | Free (done on GitHub; no Mac needed) | — |

## Steps for Google Play

1. **Make the Play developer account** at play.google.com/console and pay US$25.
   - A **personal** account is quickest. Google then asks every new app to run a **closed test
     with at least 12 testers for 14 days in a row** before it can go public
     ([Play Console help](https://support.google.com/googleplay/android-developer/answer/14151465)).
     Restaurant owners, riders, family and friends with Android phones can be the 12.
   - An **organisation** account (needs the business registered and a free D-U-N-S number) skips
     that 14-day test.
2. **Choose the app ids** before the first upload, because they can never change. The defaults are
   `com.rovofood.app`, `com.rovofood.partner` and `com.rovofood.rider`. To use your own domain,
   set the repository variable `ROVO_APP_ID_PREFIX` (for example `in.yourdomain`).
3. **Set the site**: in GitHub, Settings → Secrets and variables → Actions → Variables, add
   `ROVO_DOMAIN` with rovo's domain (the apps open `app.`, `restaurant.` and `rider.` on it).
4. **Make an upload key** once, in a GitHub Codespace (free, works in a phone browser):
   ```
   keytool -genkeypair -v -keystore upload.jks -alias rovo-upload -keyalg RSA -keysize 4096 -validity 10000
   base64 -w0 upload.jks
   ```
   Add four repository **secrets**: `ANDROID_UPLOAD_KEYSTORE_BASE64` (the long base64 text),
   `ANDROID_UPLOAD_KEYSTORE_PASSWORD`, `ANDROID_UPLOAD_KEY_ALIAS` (`rovo-upload`) and
   `ANDROID_UPLOAD_KEY_PASSWORD` (the same password unless you chose another). Keep the
   passwords somewhere safe; if the key is ever lost, Google can replace an upload key.
5. **Build**: Actions → mobile → Run workflow, tick "Make signed store builds". Each app's
   `.aab` file is in that run's Artifacts.
6. **Create the app** in Play Console, turn on Play App Signing (Google keeps the real signing
   key), and upload the `.aab` to the closed (or internal) testing track.
7. **Fill in Play's forms**: store listing (name, short and full description, 512 px icon,
   1024×500 feature graphic, at least 2 phone screenshots), category Food & Drink, content
   rating questionnaire, target audience, **Data safety** (phone number, name, address,
   location while the app is open, order history), and the **privacy policy** and **account
   deletion** web addresses.
8. After the 12-tester test (personal account), apply for production access, then send the
   customer app to production.

## Steps for the App Store (customer app)

1. **Join the Apple Developer Program** at developer.apple.com (US$99 a year). An individual
   membership needs your Apple Account with two-factor sign-in; an organisation needs D-U-N-S.
2. In **App Store Connect**, create the app with the bundle id `com.rovofood.app` (or your
   prefix + `.app`), name "rovo", primary language English (India).
3. Under Users and Access → Integrations → **App Store Connect API**, make a key with the
   **Admin** role (needed so GitHub can create the signing certificate for you). Add four
   repository secrets: `APPLE_TEAM_ID` (Membership page), `APP_STORE_CONNECT_KEY_ID`,
   `APP_STORE_CONNECT_ISSUER_ID`, and `APP_STORE_CONNECT_KEY_P8` (the whole text of the
   downloaded `.p8` file; Apple lets you download it only once).
4. **Build**: Actions → mobile → Run workflow with "Make signed store builds" and apps
   `customer`. The build goes straight to **TestFlight**; install TestFlight on an iPhone to try it.
5. **Fill in the listing**: description, keywords, iPhone screenshots (the largest iPhone size App Store Connect asks for), support
   URL, privacy policy URL, **App Privacy** answers, age rating, and a **sign-in for Apple's
   reviewer** (see below). Then submit for review.

## Needed in rovo before either store review

The **privacy policy page** is built: `https://app.<your domain>/legal/privacy`, and customer
support is at `/help`. The text is a draft. Have a lawyer approve it and fill in the company details
first (`docs/runbooks/legal-pages.md`).

**Deleting an account** is built in all three apps (customer: Account → Privacy and data; partner
apps: Account and privacy). Give Google Play this web address, which works without the app:
`https://app.<your domain>/legal/delete-account`. In the Data safety form, answer that users can ask
for deletion, and that order records are kept for tax law.

### Sign-in for the store reviewers (customer app)

rovo signs in with a WhatsApp code, which a reviewer cannot receive. While a review is running you
can give one number a fixed code:

1. Pick a mobile number **you own** that has no restaurant, rider or staff role in rovo.
2. Choose a 6-digit code that is hard to guess. The server refuses to start with a weak one (for
   example 123456, 112211, or part of the number).
3. Set `ROVO_REVIEWER_LOGINS=+91XXXXXXXXXX:YYYYYY` where the API's other secrets are, and restart
   it. The start-up log then says that reviewer sign-in is on. Use a different code for each store.
4. Put the number and code in Play Console (App content → App access) and App Store Connect (App
   Review Information → Sign-in required). Tell the reviewer to set the location to Mahabubnagar.
5. **Clear the setting and restart when the review is over.** That also ends the reviewer's session.

What it can do: sign in to the customer app as an ordinary customer called "Test (app review)". It
does not work on the restaurant, rider or admin apps, and the server refuses it if the number has any
other role. The usual limits on wrong codes apply, and each sign-in is in the audit log.

**A reviewer's order is a real order.** It reaches the restaurant you have open. Tell the restaurants
before a review, and cancel test orders by hand.

Still missing:

- **Native push notifications** (optional but recommended before the App Store): Apple may
  reject an app that only shows a website (guideline 4.2), and order alerts through the app make
  the case that it is a real app. They need a free Firebase project (Android) and the Apple key
  from step 3.
