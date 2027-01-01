# App

The station on people's phones, with its own name and icon. The music goes on with the screen off and with other apps open, the headphones and the lock screen control it, and it is there in the car. You make it from the control panel in a minute, and it costs nothing.

## Making it

1. Give the server its [domain](../README.md#your-domain-and-https) first: the app opens that address.
2. Open **App** in the menu of the station. Write the name that goes under the icon, and upload a square picture. Without one, the icon is the logo of the station.
3. Look at the **Id of the app**. It tells your app from every other one in the world, and cannot change later. The best choice is a domain of yours backwards, such as `com.example.radio`.
4. Press **Make the app**.

The app opens the public page of the station, with its theme. What you change there changes in the app too. A new version is needed only for the name, the icon and the address of the station: it comes by itself, and whoever has the app finds a notice in it.

## Android

People find **Get the app** at the foot of the public page. They download the file, open it, and allow their browser to install apps the first time. It takes less than a megabyte, and works from Android 7 on.

The app plays with the player of the phone, not with the page. If the line drops, it tries again by itself; if you have a [standby server](standby-server.md), it goes there. The sleep timer works with the screen off too. HLS is not there, because the player of Android does not play it in the form OpenRegia sends: people listen to the other addresses of the station.

### Google wants to know who makes apps

From 2027 a phone with Google's services installs an app without fuss only if who made it has told Google who they are. This holds also for the apps that do not come from Google Play. Signing up costs 25 dollars once, and a free account is enough for up to 50 phones: it is all on [Google's page](https://developer.android.com/developer-verification). Google asks for two things that are in the page **App**: the id and the fingerprint of the key. Without it people can still install the app, by a longer way that Google calls *advanced flow*.

### Google Play

To publish it there you need a developer account with Google. Take the **File for Google Play** and upload it. When the app is there, write its address under **In the stores**: its page gets the button.

Google Play signs again what it gives to people. Who installed the app from your page has to remove it before taking the one of Google Play, unless you give Google your own key when you create the app.

### In the car

With Android Auto the station is among the apps that play music, with its podcasts next to what is on air. Android Auto shows only the apps that come from Google Play. To try yours before that, open the settings of Android Auto on the phone, tap the version several times, and turn on *Unknown sources* in the developer settings.

## iPhone

Apple lets nobody give an app to other people without its developer subscription, which costs 99 dollars a year, and wants the app to be built with its tools. So OpenRegia gives you the whole project, with your name, icon and address already in: **Project for the iPhone**. The instructions are inside, for those who have a Mac and for those who have none.

CarPlay needs one more permission, which Apple gives app by app. The screen for the car is in the project already.

Until then people with an iPhone can add the public page to the Home Screen.

## The key

Phones take a new version of an app only if it is signed with the key of the old one. Yours is in the database, encrypted, and in the [backups](backups.md): keep them. **Delete the app** deletes the key too, and nobody will ever be able to update the apps that are out there.
