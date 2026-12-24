# Privacy Policy

_Last updated: 25 December 2026_

matchblox is a console for running and steering your coding agents. **Matchblox
Pocket** is its app for iPhone and iPad. This policy explains what the app does
and does not collect. The short version: there is no account, we do not track
you, and we do not sell data. Your sessions stay between your device and the
hosts you pair with.

## No account, no profile

Matchblox Pocket has no sign-up, no login, and no password. We do not create a
user profile, and we do not ask for your name, email, or contacts. Pairing with
a host — by scanning a QR code — is the only setup, and it is the consent.

## What stays on your device

- **Camera.** Used only to scan a pairing QR code. Frames are processed on your
  device and are never stored or transmitted.
- **Face ID / Touch ID.** Handled entirely by iOS to unlock the key that opens
  your console. Biometric data never leaves your device and is never seen by us.
- **Microphone and speech.** The microphone runs only while you hold the match
  at the bottom of Needs you. What you say becomes text on your iPhone, with Apple's
  on-device speech model. The audio and the text are not recorded, stored or
  sent to us, to your hosts or to anyone else. The answer is read aloud by the
  iPhone's own voice.
- **Keys.** Your SSH key and the app's device keys live in the device keychain
  (Secure Enclave–backed where available). They are not uploaded to us.

## Your sessions

When you open a host, the app connects to it **directly over SSH**, from your
device to the host you paired with. The contents of your terminal sessions are
not sent to matchblox servers, to any third party, or to any AI model.

## Your accounts

When you hand a session off in the app, the host lists its agent accounts.
The login of each account (its email and plan) goes to a paired phone, as
the limits do, over the same SSH link. It does not go to matchblox servers.

## Messages between your agents

When one of your agents sends another a message, matchblox keeps its text in a
file on that host, which only your own user can read. The file goes 14 days
after the message was read, or once both sessions are gone. A log of the sends
keeps who, to whom, when, the length and a hash, never the text. Your agents
run as your own user, so they can open these files. None of it goes to
matchblox servers.

## Notifications (the "buzz")

So a waiting agent session can reach you, the app registers a **push token** and
a **device attestation** (Apple's App Attest) with the matchblox push relay.
To deliver a notification, your host **seals its contents to a key that only
your device holds** (end-to-end encryption). As a result:

- Apple's Push Notification service and the matchblox relay carry only
  **ciphertext and a content-free placeholder** — not the session name, the
  question, or any message text. Your device opens the sealed line locally.
- The relay handles only **delivery metadata** needed to send a push (a push
  token or Live Activity channel id, and the requesting IP address, used to
  rate-limit abuse). It does not store your message content.

## Release checks (the matchblox service)

The matchblox service on each host looks for a newer release of matchblox.
This is **on by default**:

- **What.** One request when the service starts, then one a day, to GitHub:
  `https://github.com/blox-eng/matchblox/releases/latest`. It names no
  session, repository, host or person. GitHub sees what any HTTPS request
  carries, such as the host's IP address. The request does not go through
  matchblox servers.
- **The download.** When you install a release from the console, or with
  `[update] mode = "auto"`, the service downloads that release and its
  checksum from GitHub. With `gh` logged in, `gh` also asks GitHub for the
  release's build attestation, as your own `gh` login.
- **How to stop it.** Set `[update] mode = "off"` in
  `~/.config/matchblox/config.toml` on that host, then start the service
  again (see [Config](config.md) for how): it reads the config only when it
  starts. Until then it keeps its old mode: the daily request goes on, and
  under `"auto"` an install can run. Once it runs again with `"off"`, it
  makes no request, unless you press `u` on that host's row in a console.
  See [Update](config.md#update).

## What we do not do

- We do not use third-party analytics, advertising, or tracking SDKs.
- We do not track you across apps or websites.
- We do not sell or rent your data.

## Data shared with Apple

Push delivery uses Apple's Push Notification service (encrypted payloads, as
above). Device attestation uses Apple's App Attest. These are governed by
Apple's own privacy terms.

## Children

Matchblox Pocket is a developer tool and is not directed to children under 13.

## Changes

We may update this policy as the app evolves. Material changes will be noted
here with a new "last updated" date.

## Contact

Questions about privacy: **privacy@matchblox.com**. Security reports: use GitHub
private vulnerability reporting at
https://github.com/blox-eng/matchblox/security/advisories/new (see SECURITY.md).
