---
title: Phone app
description: Pair a phone with scry serve to see the fleet and answer the agent's approvals.
---

The app for iOS and Android shows the health of your clusters and the agent's conversations. When the
agent asks to change something, you can read the change and approve or deny it. You can also send a
prompt, stop a turn or start a conversation.

It is an early version: there are no store builds and no push notifications, and it does not browse
resources. The [source](https://github.com/Fraser-Isbester/scry/tree/mobile/mobile) has the build steps.

The phone talks to `scry serve` on your machine. Your kubeconfig and model keys stay there.

## Serve phones

Nothing listens on the network unless you ask for it. Give the daemon an address:

```sh
scry serve --fleet prod --phone-addr 127.0.0.1:7433
```

If a daemon is already running in the background, [stop it](/labs/scry/daemon/#run-it-in-the-foreground)
first. With `--phone-addr` it stays up until you stop it, unless you set `--idle-timeout`.

That address is only open to this machine, so put something with HTTPS in front of it. With
[Tailscale](https://tailscale.com/kb/1242/tailscale-serve), only the devices of your tailnet can reach it:

```sh
tailscale serve --bg 7433
```

To listen on another address without a proxy, give a certificate your phone trusts with
`--phone-tls-cert` and `--phone-tls-key`. scry refuses to serve other machines without one.

## Pair

```sh
scry devices pair             # or --viewer, for a phone that may only read
```

Enter the address and the code in the app. The code works once, for 10 minutes.

```sh
scry devices                  # list
scry devices revoke <id>      # ends its open connections within seconds
```

Each daemon has its own phones. If yours runs with `--socket`, give `scry devices` the same one.

## What a phone may do

A paired phone acts with your credentials, within the same limits as the terminal: a read-only context
stays read-only. On top of that:

- An approval is for one change. A phone cannot trust a cluster or change the approval mode.
- It cannot prompt a conversation that changes things without asking, whether by its mode or because
  you trusted a cluster in it. New conversations from a phone are in `safety`.
- It cannot open a shell, forward a port or edit an object directly.

The app asks for your face, finger or passcode before it approves. The daemon logs what each phone did.
