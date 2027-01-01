# People, sign-in and API keys

**System > Users and roles** decides who gets in and what each person can do. A role is a set of permissions, and a person can have more than one. DJs who broadcast with a program do not need a user: they are created in the station.

## Sign in with Google, Keycloak or Authentik

From version 2.0.0 people can use an account they already have. It works with Google, Keycloak, Authentik and every service that speaks OpenID Connect. Passwords and passkeys keep working as before, and without a service nothing changes.

Only an administrator can add a service, under **System > Users and roles > Sign in with another account**:

1. Write the public address of OpenRegia under **System > Settings**, if it is not there yet.
2. Press **Add a service** and choose which one. The window shows a **return address**: you need it in the next step.
3. In the other service, register OpenRegia as a web application and give it that return address:
   - **Google**: in the [Google console](https://console.cloud.google.com/auth/clients), a client of the type "Web application". The return address goes under "Authorized redirect URIs".
   - **Keycloak**: in your realm, a client of the type "OpenID Connect" with "Client authentication" on. The return address goes under "Valid redirect URIs". The address of the service ends with `/realms/` and the name of the realm.
   - **Authentik**: an application with an "OAuth2/OpenID" provider. The address of the service is the one that Authentik calls "OpenID Configuration Issuer".
4. Copy the client ID and the secret into OpenRegia, and save. OpenRegia asks the service whether it is there: if the address is wrong, it says so right away.

The button appears on the sign-in page.

### Who gets in

- **Whoever is here already**, with the same email address, gets into their own account. From then on OpenRegia recognizes them even if the address changes.
- **Whoever is not here yet** stays outside. You can let them in with a role of your choice, which cannot be administrator, and only from one domain. With Google the domain is required, because anyone can have a Google account.
- **Whoever has another address there** signs in with the password once and links the account under **My account > Sign-in and security**.

Whoever has [two-step verification](#two-step-verification) is still asked for the code.

OpenRegia believes an address only when the service says that it has checked it. Some services of your own do not say it. If you write the addresses there yourself, turn on **Its email addresses are right**. Leave it off if people can change their own address: they could write someone else's and get into that account.

If someone leaves the group, turning off their account in the other service is not enough: delete the user here too, or at least sign their devices out.

If something does not work, **System > Server status** has the log with the reason.

### Two-step verification

Under **My account > Sign-in and security** everyone can turn on a code from their phone, and add passkeys: a fingerprint, a face or the PIN of the device.

## API keys

A program can do with a key what you do with the pages. You create them under **My account > API keys**, and the whole list of addresses is under **My account > API documentation**. A key goes in the `X-API-Key` header, or in `Authorization: Bearer`.

From version 2.0.0 a key can be smaller than its owner:

- **Until when it works**: 30 days, 90 days, one year, or until you delete it.
- **What it can do**: the permissions you choose, in the stations you choose. A key never does more than its owner.
- **It can only look**: it reads and changes nothing.

A key with limits cannot touch the account: no other keys, no password, no devices. For example, a program that shows the music on your website needs only "See the station", and a [collector of numbers](upkeep.md#prometheus-and-grafana) only "See logs and activity".

If you go [back to 1.x](upkeep.md#going-back-from-20-to-1x), which does not know limits, the keys with limits or an end stop working there, instead of opening everything. They work again with 2.0.
