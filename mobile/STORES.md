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

These are app features, not store steps; they are not built yet.

The **privacy policy page** is built: `https://app.<your domain>/legal/privacy`, and customer
support is at `/help`. The text is a draft. Have a lawyer approve it and fill in the company details
first (`docs/runbooks/legal-pages.md`).

- **Delete my account inside the app.** Both stores require it for apps where people create an
  account. Play also asks for a web page where people can ask for deletion.
- **A sign-in that store reviewers can use.** rovo signs in with a WhatsApp code, which a
  reviewer cannot receive. The usual answer is one review phone number with a fixed code that
  only works for that number.
- **Native push notifications** (optional but recommended before the App Store): Apple may
  reject an app that only shows a website (guideline 4.2), and order alerts through the app make
  the case that it is a real app. They need a free Firebase project (Android) and the Apple key
  from step 3.
