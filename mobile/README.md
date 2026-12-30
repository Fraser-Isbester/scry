# scry mobile

A phone companion for `scry serve`, for iOS and Android. It is for the person
on call: see that an agent wants approval, read what it would change and where,
and approve or deny it. It also shows the health of the fleet and lets you read
an agent's conversation, prompt it, stop it, or start a new one.

The phone talks only to your own server, usually over Tailscale HTTPS. There is
no account and no service in between.

## How it behaves

- **Pairing.** `scry devices pair` prints a one-time code for a daemon started
  with `scry serve --phone-addr`. Type in the daemon's address and the code, or
  open a `scry://pair?url=<encoded>&code=<code>` link, which fills in the
  form and waits for a tap. Only `https://` is accepted, except for
  `localhost` and `127.0.0.1`. An Android emulator reaches a daemon on its
  host that way after `adb reverse tcp:7433 tcp:7433`.
- **The key** is kept in the iOS keychain or Android keystore, on this device
  only, and never logged or shown.
- **Approving** asks for the phone's lock first (face, finger or passcode). A
  phone with no lock asks for a second tap instead, and says so. The request is
  compared with what the server has pending before and after the unlock; if it
  changed, nothing is sent. An approval is for one change, never for a cluster.
- **Losing the connection** does not clear the screen. Everything is marked as
  old, with its age, and nothing can be approved until the server is back.
- **Leaving the screen** before an approval went out stops it.
- **A key store that does not answer** is not taken for an unpaired phone: the
  key is left alone and the app offers to read it again.

## Develop

Needs Node 22.18 or newer.

```shell
npm ci
npm run fake-server      # a scripted fleet on http://localhost:7433
npm run web              # the app in a browser, for working on screens
```

Pair with `http://localhost:7433` and the code `DEMO1-23456`. The top of
`dev/fake-server.mjs` lists situations you can stage, such as
`curl -X POST localhost:7433/__dev/drop`. The web build is only for testing: a
browser has no keychain, so it holds the key for as long as the tab is open. A
real `scry serve` does not have to allow requests from web pages.

`npm run ios` and `npm run android` start the same app for a simulator or
device.

```shell
npm test                 # unit tests, run by node itself
npm run typecheck
npx expo install --check # package versions against the SDK
```

`scripts/make-assets.sh` redraws the icon and splash images (ImageMagick).

## Build

`ios/` and `android/` are generated from `app.json` and not committed.

```shell
npx expo run:ios --configuration Release     # needs a Mac with Xcode
npx expo run:android --variant release       # needs the Android SDK
```

Or in the cloud, with an Expo account:

```shell
npx eas-cli@latest build --platform all
```

EAS asks to create `eas.json` and a project id the first time.

## Dependencies

Beyond Expo, React and React Native:

| Package | Why |
|---|---|
| `expo-router` | Native navigation, the back gesture and the pairing link |
| `expo-linking`, `expo-constants`, `react-native-screens`, `react-native-safe-area-context` | Required by `expo-router`; safe areas and the device name are used directly |
| `expo-secure-store` | Keychain and keystore |
| `expo-local-authentication` | The unlock before an approve |
| `expo-splash-screen`, `expo-status-bar`, `expo-system-ui` | Launch screen, and dark and light system bars |
| `react-dom`, `react-native-web` | The web build, for testing |

## Limits

- No push notifications. The app learns of an approval only while it is open.
- One server at a time.
- No browsing of resources, logs or metrics.
- A session's mode and its trusted clusters can only be changed on the desktop.
  Sessions that apply changes without asking cannot be prompted from a phone.
- Not signed and not in any store.
- A release build on Android refuses plain `http://`, so the `localhost` exception
  works in development builds only.
