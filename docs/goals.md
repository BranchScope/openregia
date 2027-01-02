# Goals and thanks

_From version 1.10.0._ Say what you need money for, show how far you are, and thank by name who helps. It is under **Live shows > Goals and thanks**, for those who can use the Studio.

**The money never passes from here.** People give on the page of the service you use, and it goes straight to your account there. The service only tells OpenRegia the name and the amount.

## A goal

1. Press **New goal**. Write what you need, how much, and what you already have. Without a sum there is no bar, only the thanks.
2. Under **Where to give** paste the address of your page on Ko-fi, PayPal, Stripe or another service. It becomes the button on the public page.
3. Choose where people see it: on the public page, and in the [live video](live-video.md) always, or now and then, for 25 seconds every five minutes and each time somebody gives.

There is one active goal at a time. The others stay in the list, and you can make one of them active again.

## Gifts that arrive by themselves

Press **Connect a service**. For each one the window gives you an address to paste there, and asks for the secret that tells true messages from fake ones.

| Service | Where to paste the address | Good to know |
|---|---|---|
| Ko-fi | ko-fi.com/manage/webhooks | The verification token is on the same page, under Advanced |
| PayPal | Account settings, Notifications, Instant payment notifications | You need a business account. Every payment counts, also the ones that are not gifts. OpenRegia asks PayPal whether each message is true |
| Stripe | Developers, Webhooks | Create a payment link, and add to it an optional text field called Name: without it nobody can be thanked by name |
| Buy Me a Coffee | Integrations, Webhooks | The signing secret is there |
| Anything else | Any program that can send a web request | The window has an example |

- The addresses are secret: who has one could add gifts that don't exist. **Make new addresses** closes the old ones.
- The same gift told twice counts once.
- You can write gifts down by hand too, such as the ones received in cash.
- A gift in another currency doesn't count until you write what it is worth: OpenRegia doesn't know the exchange rates.

These services have been tried with messages written as their guides say, not with real accounts. After you connect one, make a small gift yourself and look at whether it arrives.

## Thanks

When a gift arrives, a card with the name appears for twelve seconds on the public page and in the live video. **Try the thanks** shows it with a made-up name.

**You check the name first.** People can write anything as a name, so it waits for **Say thanks**, on this page or in the **Studio**. If you turn that off, names go out by themselves. Who leaves no name is thanked without one, and **Take the name off the page** removes one at any time. The amount is said only if you choose so.

## An address of their own for supporters

_From version 1.16.0._ Whoever gives a sum you choose, or more, gets a code. With it they hear the station without ads, or with a quality that only they have. It is off until you turn it on: **Live shows > Goals and thanks > Who supports you**, for those who can change the station's profile.

1. Turn on **Give supporters their own address**, and choose the sum, the currency and how many days it lasts. Another donation with the same email makes it longer.
2. **Without ads**: while the others hear the ad, they hear some music, from a playlist of yours or from any track. It is not in the list of the tracks played, but it is in the [reports for collecting societies](reports.md), with how many people heard it.
3. **A quality that only they have**: in **Station > Audio** add a quality and turn on **Only for supporters**. The others don't see it, and its address doesn't open without a code.
4. Copy the address of the page where they find the code, and put it among the thanks of the service where people give. On Stripe, use the longer one as the page after the payment: the code appears by itself.

**How the code gets there.** If they left an email to the service and your server can send emails (**System > Settings**), it leaves by email. Otherwise they write the number of the payment on that page. These services pass on the email only if the person left one.

**How they use it.** On the public page they write the code once, and that device remembers it. For a radio, a speaker or an app there is an address, such as `https://radio.example.com/listen/radio/ABCDEFGHJKLM`, that needs nothing else. When the days are over it doesn't go silent: it plays what everybody hears.

**If an address goes around.** When one plays at once in more places than you allow, the Overview tells you, and [Telegram](notifications.md) too if you use it. People in the same house count as one place, and a phone that moves from Wi-Fi to the mobile network may count as two for a moment. **Give a new address** closes the old one at once, wherever it is playing, and sends the new one. Nothing is closed by itself.

You can also give an address by hand, to a friend or to who gave in cash, with or without an end.

### What to know

- Without ads works on the MP3 and AAC qualities and on the automatic one. On FLAC, Ogg Vorbis and Opus, and on a stream that comes from elsewhere, the ads stay.
- Around each ad everybody hears about a second of silence, only while a supporter is listening. Who connects in the few seconds before an ad may hear that one.
- Donations in another currency, or smaller, give no code by themselves. Nor does a second donation without an email make the first one longer: it makes a new code.
- **Subscriptions.** With Stripe, from version 1.19.1, every payment arrives: whoever connected it before adds the event `invoice.paid` to the webhook, on Stripe. Those after the first have no name and no words, because Stripe does not send them again. With Buy Me a Coffee only the first one arrives: give more days by hand.
- The name and the email of supporters are kept here until you delete the person from the list. They go with the station when you delete it.

## Before you ask for money

In some countries a fundraiser has rules of its own, about taxes, about who may organize it, about what to declare. OpenRegia doesn't know them: ask first. And an announcement on air that asks for money may count as advertising for your music license.
