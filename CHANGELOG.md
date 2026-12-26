# Changelog

## [0.9.0](https://github.com/craigh33/bothy/compare/v0.8.0...v0.9.0) (2026-12-26)


### Features

* **cloud:** run Google Cloud and Azure Storage emulators in Bothy ([#52](https://github.com/craigh33/bothy/issues/52)) ([3745fd4](https://github.com/craigh33/bothy/commit/3745fd4b6d1e2c8d25885f347e3f0e62cff9bb8f))
* **cluster:** run Bothy on existing Kubernetes contexts ([#53](https://github.com/craigh33/bothy/issues/53)) ([f8a1873](https://github.com/craigh33/bothy/commit/f8a18738a54e7c525d3c2cd86888622245324f0b))
* **deps:** use PostgreSQL 19 for new volumes and retain 16 for existing data ([#37](https://github.com/craigh33/bothy/issues/37)) ([892cc92](https://github.com/craigh33/bothy/commit/892cc92e78a06a0858e07fd2d3221306daa3eed9))
* **tui:** add a command palette backed by a shared Go client ([#57](https://github.com/craigh33/bothy/issues/57)) ([f5f05cd](https://github.com/craigh33/bothy/commit/f5f05cdc28ee19278ff464880276318c3994b05b))
* **tui:** manage workspace lifecycle and config watching ([#56](https://github.com/craigh33/bothy/issues/56)) ([519b543](https://github.com/craigh33/bothy/commit/519b54364778a1a14613c3e9c08788e7e3f44ea1))
* **tui:** manage workspace service switches from the dashboard ([#55](https://github.com/craigh33/bothy/issues/55)) ([c5d9bd5](https://github.com/craigh33/bothy/commit/c5d9bd5ce015bc143a7d987984da0e79b5d45df1))
* **workspace:** switch services and watch configuration changes ([#54](https://github.com/craigh33/bothy/issues/54)) ([9e870c5](https://github.com/craigh33/bothy/commit/9e870c52082bb8af9d00e162086c99d1de35b94a))


### Bug Fixes

* bound the expanded size of Lambda ZIP artifacts ([#30](https://github.com/craigh33/bothy/issues/30)) ([1d16913](https://github.com/craigh33/bothy/commit/1d169136e895d36a74c2d61b8342372ff2e596e2))
* **deps:** use PostgreSQL 17 with matching PostGIS 3.5 binaries ([#38](https://github.com/craigh33/bothy/issues/38)) ([b29c157](https://github.com/craigh33/bothy/commit/b29c15799b853188f1c3cfdbd0a3ffcfe6668997))
* **helm:** validate local source choices before saving ([#49](https://github.com/craigh33/bothy/issues/49)) ([b41ffcc](https://github.com/craigh33/bothy/commit/b41ffccccf67b808454e1868e02650efcc01ef9c))
* **postgres:** match the server to the stored database version ([#47](https://github.com/craigh33/bothy/issues/47)) ([9237941](https://github.com/craigh33/bothy/commit/9237941d5f4a4521883de8c528e4950f49815d5b))
* **workspace:** isolate unreadable state and protect shared aliases and ports ([#48](https://github.com/craigh33/bothy/issues/48)) ([4abe57d](https://github.com/craigh33/bothy/commit/4abe57d08ad90dba1ec69fc3d1c28cdb3063f82e))
* **workspace:** keep the cleanup target through failed launches ([#51](https://github.com/craigh33/bothy/issues/51)) ([a4ab6d9](https://github.com/craigh33/bothy/commit/a4ab6d928957c8f2d09923d97ff108001d82d4f1))
* **workspace:** stop unused add-ons when switching profiles ([#50](https://github.com/craigh33/bothy/issues/50)) ([4815833](https://github.com/craigh33/bothy/commit/4815833d1c40c46335d8b26f0b60592df5e79e5f))

## [0.8.0](https://github.com/craigh33/bothy/compare/v0.7.0...v0.8.0) (2026-12-24)


### Features

* deploy pinned Helm charts from repositories and OCI registries ([#22](https://github.com/craigh33/bothy/issues/22)) ([dd7c0ea](https://github.com/craigh33/bothy/commit/dd7c0eaaa528b72c660507014c1bccdd0e4217bb))

## [0.7.0](https://github.com/craigh33/bothy/compare/v0.6.0...v0.7.0) (2026-12-24)


### Features

* deploy and watch local Helm charts from bothy.yaml ([#19](https://github.com/craigh33/bothy/issues/19)) ([c18f28b](https://github.com/craigh33/bothy/commit/c18f28b1a88b8817610ccbff52362152589f89fb))

## [0.6.0](https://github.com/craigh33/bothy/compare/v0.5.0...v0.6.0) (2026-12-24)


### Features

* inspect services and telemetry from the terminal ([#16](https://github.com/craigh33/bothy/issues/16)) ([cc5fbaa](https://github.com/craigh33/bothy/commit/cc5fbaa3339fd73f20cf391b957f7be579aadf96))

## [0.5.0](https://github.com/craigh33/bothy/compare/v0.4.0...v0.5.0) (2026-12-24)


### Features

* connect applications and jobs to built-in services ([#12](https://github.com/craigh33/bothy/issues/12)) ([4d4b5fe](https://github.com/craigh33/bothy/commit/4d4b5fe82de5a730b9bffd422d7787e44401a409))

## [0.4.0](https://github.com/craigh33/bothy/compare/v0.3.0...v0.4.0) (2026-12-24)


### Features

* add managed databases, message brokers and service diagnostics ([#10](https://github.com/craigh33/bothy/issues/10)) ([63eae1f](https://github.com/craigh33/bothy/commit/63eae1f6713b094752644a86d3cf44bb56d534ab))
* isolate named environments and copy PostgreSQL snapshots between them ([#8](https://github.com/craigh33/bothy/issues/8)) ([f9ff07c](https://github.com/craigh33/bothy/commit/f9ff07c1adaf249abdba3a62f435fcf8029fe86d))

## [0.3.0](https://github.com/craigh33/bothy/compare/v0.2.0...v0.3.0) (2026-12-24)


### Features

* discover sibling repositories and route services across worktrees ([#6](https://github.com/craigh33/bothy/issues/6)) ([96fb371](https://github.com/craigh33/bothy/commit/96fb371f40c283c0044ce8696e0b4df658471dc3))

## [0.2.0](https://github.com/craigh33/bothy/compare/v0.1.0...v0.2.0) (2026-12-24)


### Features

* import Compose services and manage running workspaces ([#2](https://github.com/craigh33/bothy/issues/2)) ([96d4c9c](https://github.com/craigh33/bothy/commit/96d4c9c033e4e8bd071e75733ea7089c1a258a3f))
* run Bothy and its release tooling in Go ([#4](https://github.com/craigh33/bothy/issues/4)) ([5e0aa50](https://github.com/craigh33/bothy/commit/5e0aa500ac416792918cbc93b5fb50eba4364a90))
* run isolated development stacks from project checkouts ([#1](https://github.com/craigh33/bothy/issues/1)) ([76dfccd](https://github.com/craigh33/bothy/commit/76dfccdc342ce09104e3da5cac923a0b3a282cef))


### Bug Fixes

* account for the Zot image cache in the Apple disk budget ([6c48b60](https://github.com/craigh33/bothy/commit/6c48b60a105bfa749d28a27370cfab09bf60a10a))
