---
title: What scry will not do
description: The rules that hold everywhere, for you and for the agent.
---

**It never answers for the wrong cluster.** A cluster that cannot be found or reached is named and
refused. scry does not fall back to another one, or show one cluster's data as another's. A figure it
does not have is `n/a`, never `0`, and a list that is still loading is not an empty one.

**A read-only context writes nothing.** That holds for each context, whoever asks: a key, a plugin
marked `dangerous`, or the agent in any mode. A fleet with both kinds shows `[MIXED]`.

**A row that stands for several clusters cannot be changed.** Pick the cluster first.

**It never uses credentials it finds in a cluster.** Istio's remote secrets hold some. scry reads the
API server's address from them, to match it with a context of your own kubeconfig, and nothing else.

**Model keys stay where they are.** They come from an environment variable or a command you name.
They are not saved, logged, shown or passed to other MCP servers.

**The agent cannot approve itself.** Approval comes from you, from the mode you chose or from a
cluster you trusted. Text in a log or an object does not count.

## Make a context read-only

For a session, `scry --readonly`. For good, set `readOnly: true` in `config.yaml` for all contexts, or
in [one context's file](/labs/scry/config/#one-context). `--write` lifts it for a session.

Your cluster's own [RBAC](/labs/scry/rbac/) still applies, and is the limit that cannot be lifted from
your side.

## Report a vulnerability

See [SECURITY.md](https://github.com/Fraser-Isbester/scry/blob/master/SECURITY.md).
