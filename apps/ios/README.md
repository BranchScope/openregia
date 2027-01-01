# The iPhone app of @NAME@

Made by OpenRegia. It needs a Mac with Xcode 16 or newer, or a repository on GitHub, and a subscription to Apple's
developer program: without one, Apple lets nobody give an app to other people.

## With a Mac

1. Open `Station.xcodeproj`. Under *Signing & Capabilities* choose your team.
2. *Product → Archive*, then *Distribute App → App Store Connect*.
3. On https://appstoreconnect.apple.com create the app with the identifier `@ID@`, and choose the build that has just
   arrived. TestFlight gives it to up to 10,000 people while you wait for the review.

## Without a Mac

Put these files in a private repository of yours on GitHub: `.github/workflows/build.yml` builds the app on a machine of
theirs and sends it to App Store Connect. Under *Settings → Secrets and variables → Actions* add:

| Secret | Where it is |
| --- | --- |
| `TEAM` | https://developer.apple.com/account, *Membership details*, Team ID |
| `KEY_ID`, `KEY_ISSUER`, `KEY` | https://appstoreconnect.apple.com/access/integrations/api, a key with the *Admin* role. `KEY` is the whole content of the `.p8` file |

Then start it from the *Actions* tab. Create the app on App Store Connect first, with the identifier `@ID@`.

## In the car

Apple gives the permission for CarPlay by hand, app by app: ask for *CarPlay Audio App* on
https://developer.apple.com/contact/carplay/. When they say yes, add the *CarPlay* capability under *Signing & Capabilities*
and turn on `com.apple.developer.carplay-audio`. The screen for the car is already in `App/Car.swift`.

## When something changes

If you change the name, the icon or the address of the station, download this project again: the new one has a higher
version number. Your signing choices are in the project file: set the team again.
