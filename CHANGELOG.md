# Changelog

## [0.6.0](https://github.com/Fraser-Isbester/scry/compare/v0.5.0...v0.6.0) (2026-12-24)


### ⚠ BREAKING CHANGES

* rename bosun to scry, split docs, and add static site

### Features

* **api:** add sessionlog redaction, watch/read/trust RPCs, and GVR/capability parity ([c6adb45](https://github.com/Fraser-Isbester/scry/commit/c6adb4500d6d37ebbab24c2b4deb762329026826))
* **api:** define bosun v1 gRPC services and generate Go stubs ([97bb013](https://github.com/Fraser-Isbester/scry/commit/97bb013fe1ea92fa65829ee6022e98561462896b))
* **cmd:** add bosun serve UDS daemon with idle timeout and auto-attach helper ([d225eba](https://github.com/Fraser-Isbester/scry/commit/d225eba0dc23fff00bbb0ec72a5efccd559e7fc0))
* **cmd:** wire bosun root command to persistent UDS daemon and remote workspace ([cfd1e87](https://github.com/Fraser-Isbester/scry/commit/cfd1e87a1743e516f79963f753c49dc93ed2fdb6))
* **remote:** add gRPC client SDK and workspace-FSM-backed agent navigation ([713b418](https://github.com/Fraser-Isbester/scry/commit/713b418f5b6cd688711b89d3da6a477477495503))
* rename bosun to scry, split docs, and add static site ([0c12498](https://github.com/Fraser-Isbester/scry/commit/0c12498d754fd7e1864225f8a07745743fc7c5c7))
* **server:** implement bosun core gRPC server, UDS transport, and pluggable runner hub ([4df9d32](https://github.com/Fraser-Isbester/scry/commit/4df9d32c47bf126df1b604d9e0ee772144483c6a))
* **server:** wire built-in agent loop runner into bosun serve for persistent sessions ([1979e4f](https://github.com/Fraser-Isbester/scry/commit/1979e4faa8efc40049a5f714ff6dcbd17c2e4ffd))
* **sessionlog:** add append-only JSONL agent session log and replay store ([0d28d3d](https://github.com/Fraser-Isbester/scry/commit/0d28d3d6eea733d501c0dc761e317f1b9d4bf253))
* **view:** hydrate and persist agent tabs via AgentService across TUI restarts ([5eeafdd](https://github.com/Fraser-Isbester/scry/commit/5eeafdd3d0b6ef6f2cde17e9f4b8a3c4b636a10c))
* **view:** wire TUI viewport and agent context to Workspace FSM and remote gRPC stream ([bd07feb](https://github.com/Fraser-Isbester/scry/commit/bd07febed2f269fb29a8d012b7b68e3a763af68f))
* **workspace:** add pure Workspace finite state machine, capability table, and store ([a901521](https://github.com/Fraser-Isbester/scry/commit/a901521fcc8ce66011b3f1b5f7fc239920f7f306))


### Bug Fixes

* **agent:** ask before filing a public bug report ([#102](https://github.com/Fraser-Isbester/scry/issues/102)) ([c20528c](https://github.com/Fraser-Isbester/scry/commit/c20528ca05611e6c4c5469bb880bdb4909cbd6a5))
* **agent:** route fired watch events to the owning agent session ([40f3c85](https://github.com/Fraser-Isbester/scry/commit/40f3c85d757ad2a1f773e3a1d47d873064c450cf))
* **cmd:** use active/default namespace instead of all in initial server workspace ([13521c3](https://github.com/Fraser-Isbester/scry/commit/13521c3246cd72c808daea36fab60afd044fadfb))
* **discover:** populate default BaseURL via Validate before checking candidate models ([0cbec78](https://github.com/Fraser-Isbester/scry/commit/0cbec7810704c136e8af9fd9732a8154f5c7acd1))
* **e2e:** isolate e2e harness from shared daemon socket and add --sessions-dir flag ([4f961a4](https://github.com/Fraser-Isbester/scry/commit/4f961a4a0978e85f0b9bbd3706f8520c64083f96))
* **gpu:** respect Env timeout when waiting for informer cache sync ([#87](https://github.com/Fraser-Isbester/scry/issues/87)) ([4306864](https://github.com/Fraser-Isbester/scry/commit/4306864dfecaeac70b17751444cbbf27e7ca8feb))
* **model:** copy the table listeners on removal ([c20528c](https://github.com/Fraser-Isbester/scry/commit/c20528ca05611e6c4c5469bb880bdb4909cbd6a5))
* **server:** match discovered provider to model family and prefer Vertex Gemini ([#84](https://github.com/Fraser-Isbester/scry/issues/84)) ([d8cf532](https://github.com/Fraser-Isbester/scry/commit/d8cf532b10c9f7f77aa18ee5d863432304d900bb))
* **server:** validate discovered agent defaults, set WritesEnabled, and prevent stale fleet echo reverts ([87d6b24](https://github.com/Fraser-Isbester/scry/commit/87d6b242dc9463944ff487fb58ca2d598cfb7eac))
* **server:** wire fleet sync, zero-config discovery, RO gating, watch RPCs, and safety fixes ([805177b](https://github.com/Fraser-Isbester/scry/commit/805177bb5572fd626f1c1d5e2fb1808360ca853f))
* **ui:** update splash logo art to SCRY and default logo/water color to teal ([#85](https://github.com/Fraser-Isbester/scry/issues/85)) ([a93a820](https://github.com/Fraser-Isbester/scry/commit/a93a820399c496ef9d7172008d117ec89640f952))
* **view:** fix Ctrl-W deadlock, no-creds UX, active tab border, and agent polish ([1f488ed](https://github.com/Fraser-Isbester/scry/commit/1f488ed12459c8c342250f0612dde5da40436a25))
* **view:** guard projectTableView panic, show faults badge, and sync fleet header immediately ([8525588](https://github.com/Fraser-Isbester/scry/commit/85255886e24e454db343528ca8f390163f73f8d7))
* **view:** keep the grouping of fleet tables when the first workspace snapshot comes late ([c20528c](https://github.com/Fraser-Isbester/scry/commit/c20528ca05611e6c4c5469bb880bdb4909cbd6a5))
* **view:** pass plain resource path and owning cluster when projecting LogView ([#97](https://github.com/Fraser-Isbester/scry/issues/97)) ([90c6dfe](https://github.com/Fraser-Isbester/scry/commit/90c6dfe771185d24734b14cb287c6a4003ad58e5))
* **view:** sync fleet/nav, scope multi-tab approvals, wire remote watches and replay ([ab603a4](https://github.com/Fraser-Isbester/scry/commit/ab603a49f4acf4e7291b258d255ea092f00269f7))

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
