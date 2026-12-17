# Changelog

## [0.5.0](https://github.com/Fraser-Isbester/bosun/compare/v0.4.0...v0.5.0) (2026-12-17)


### Features

* **agent:** allow agent to drive session navigation, sorting, and fleet focus ([#65](https://github.com/Fraser-Isbester/bosun/issues/65)) ([1a231e7](https://github.com/Fraser-Isbester/bosun/commit/1a231e799dae6466451b24f878c516b31cb00512))


### Bug Fixes

* **config:** avoid nil dereference and cross-context overwrite on save ([#61](https://github.com/Fraser-Isbester/bosun/issues/61)) ([03ef21b](https://github.com/Fraser-Isbester/bosun/commit/03ef21b7985335d6e2be3224d606fc78ab8179ef))
* **model1:** keep wide-only columns wide when merging mixed GPU headers ([#62](https://github.com/Fraser-Isbester/bosun/issues/62)) ([2ac54c3](https://github.com/Fraser-Isbester/bosun/commit/2ac54c3af6a7beb17c75eb4202e6ed32506db46b))
* **readme:** update logo image size and remove emblem ([c6841fe](https://github.com/Fraser-Isbester/bosun/commit/c6841fe01c8f90baf0f8aad859c30312d847fbb6))
* **watch:** avoid blocking cache-only reads on RBAC checks ([#63](https://github.com/Fraser-Isbester/bosun/issues/63)) ([24af7f5](https://github.com/Fraser-Isbester/bosun/commit/24af7f5d2a59ecd8bd1b2270494f05a4a4263caf))

## [0.4.0](https://github.com/Fraser-Isbester/bosun/compare/v0.3.0...v0.4.0) (2026-12-17)


### Features

* **agent:** hint slash commands, resolve resources several groups serve, and clean up ([#53](https://github.com/Fraser-Isbester/bosun/issues/53)) ([2b287bb](https://github.com/Fraser-Isbester/bosun/commit/2b287bbf280b171eb89644c979ddb3b08bedb57b))
* **agent:** show the mode by the input, rename skip to danger, print /help and complete names ([#55](https://github.com/Fraser-Isbester/bosun/issues/55)) ([99cac05](https://github.com/Fraser-Isbester/bosun/commit/99cac05078fa4b624e69b28892ca33b18003a0f8))
* **agent:** treat the fleet as the scope, not one cluster ([#56](https://github.com/Fraser-Isbester/bosun/issues/56)) ([7246bbc](https://github.com/Fraser-Isbester/bosun/commit/7246bbc90342df04e6dc81caf07dbea5b47a705c))
* **ui:** start with a drop of water whose ripple uncovers the app ([#52](https://github.com/Fraser-Isbester/bosun/issues/52)) ([20dfe86](https://github.com/Fraser-Isbester/bosun/commit/20dfe86fb5a5f09e2a528e857a8c6dcd208fdad4))


### Bug Fixes

* **dao:** start when a cluster cannot be reached ([#57](https://github.com/Fraser-Isbester/bosun/issues/57)) ([84958e4](https://github.com/Fraser-Isbester/bosun/commit/84958e44123111cea04bed4716e31f696f81b576))

## [0.3.0](https://github.com/Fraser-Isbester/bosun/compare/v0.2.0...v0.3.0) (2026-12-16)


### ⚠ BREAKING CHANGES

* redesign the terminal UI and complete the rename to Bosun ([#40](https://github.com/Fraser-Isbester/bosun/issues/40))

### Features

* **agent:** choose when changes ask, and ask once per job ([#43](https://github.com/Fraser-Isbester/bosun/issues/43)) ([b46cdb5](https://github.com/Fraser-Isbester/bosun/commit/b46cdb54060d9768949871849fa56617bea1c6bd))
* **agent:** keep the conversation when switching models ([#50](https://github.com/Fraser-Isbester/bosun/issues/50)) ([dee73ff](https://github.com/Fraser-Isbester/bosun/commit/dee73ff0644e05d7b067797116df72682e04b70d))
* **agent:** use the best model available and choose others with /model ([#42](https://github.com/Fraser-Isbester/bosun/issues/42)) ([f233ada](https://github.com/Fraser-Isbester/bosun/commit/f233adad055fc65c5d23c98178941079fb1f9435))
* **brew:** add bo symlink alias for bosun ([#47](https://github.com/Fraser-Isbester/bosun/issues/47)) ([4ca2b03](https://github.com/Fraser-Isbester/bosun/commit/4ca2b038b7b83db654613029c4fbf8e45d4381ce))
* redesign the terminal UI and complete the rename to Bosun ([#40](https://github.com/Fraser-Isbester/bosun/issues/40)) ([624d5b8](https://github.com/Fraser-Isbester/bosun/commit/624d5b84a5db9700fd9feec7266c3411ba3db571))


### Bug Fixes

* **agent:** keep conversations with Fable and Gemini going past the first step ([#45](https://github.com/Fraser-Isbester/bosun/issues/45)) ([f698336](https://github.com/Fraser-Isbester/bosun/commit/f6983369404e12dfd3767436dd3ddfda85f11a55))
* **sim:** unify in-process fleet and GPU simulators under hack/fleetlab ([#49](https://github.com/Fraser-Isbester/bosun/issues/49)) ([0206fbf](https://github.com/Fraser-Isbester/bosun/commit/0206fbf4991afdfe45e8c2b8b8fcd467fb181a99))

## [0.2.0](https://github.com/Fraser-Isbester/bosun/compare/v0.1.2...v0.2.0) (2026-12-15)


### Features

* add GPU topology, faults, DCGM/inference packs, ops agent harness, and parallel fleet logs ([dd849b2](https://github.com/Fraser-Isbester/bosun/commit/dd849b25e840fb377a5434e40503b14d792ed6e7))
* rename project, module, binary, and Homebrew formula to bosun ([739d9fd](https://github.com/Fraser-Isbester/bosun/commit/739d9fd17b7283d1ba488eb17c80c52eb103b552))
* **ui:** K9r header art and a winged splash ([#37](https://github.com/Fraser-Isbester/bosun/issues/37)) ([fe8e799](https://github.com/Fraser-Isbester/bosun/commit/fe8e7995f79b8da9c3f43a4ae9eeb181f5cb7110))
