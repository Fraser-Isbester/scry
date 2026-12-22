---
title: Skins
description: Customize scry's color theme using bundled skins or your own YAML skin file.
---

`scry` ships with bundled skins under `skins/` (including the default `scry` dark/teal theme, `dracula`, `nord`, `gruvbox-dark`, `rose-pine`, `solarized-dark`, `one-dark`, `kanagawa`, `everforest-dark`, `modus-vivendi`, and more).

## Selecting a skin

Set the skin globally in `config.yaml`:

```yaml
scry:
  ui:
    skin: nord
```

Or per context in `clusters/<cluster>/<context>/config.yaml`, or via the `SCRY_SKIN` environment variable:

```shell
SCRY_SKIN=dracula scry
```

Custom skin YAML files can be placed in `$XDG_CONFIG_HOME/scry/skins/<name>.yaml`. See [`SKINS.md`](https://github.com/Fraser-Isbester/scry/blob/master/SKINS.md) in the repository for the full gallery and token reference.
