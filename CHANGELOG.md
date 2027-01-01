# Changelog

## [0.10.0](https://github.com/craigh33/bothy/compare/v0.9.0...v0.10.0) (2027-01-01)


### Features

* **desktop:** unify Workspace, Library and Console ([#102](https://github.com/craigh33/bothy/issues/102)) ([2529ac9](https://github.com/craigh33/bothy/commit/2529ac93cfec51020208933b2842f3ce72ba66be))
* organise the desktop library by workspace and environment ([#99](https://github.com/craigh33/bothy/issues/99)) ([11527b1](https://github.com/craigh33/bothy/commit/11527b10f2624602a49b81032093cd05f387e823))
* **tui:** add Workspace, Library and Console views ([#100](https://github.com/craigh33/bothy/issues/100)) ([d2c0d62](https://github.com/craigh33/bothy/commit/d2c0d62a356e4a82d0b7665351e0d880b4e4841f))


### Bug Fixes

* **desktop:** preserve log reading position and follow through resizes ([#98](https://github.com/craigh33/bothy/issues/98)) ([740b945](https://github.com/craigh33/bothy/commit/740b945fb701ba34251b1574428938b171d22518))

## [0.9.0](https://github.com/craigh33/bothy/compare/v0.8.0...v0.9.0) (2026-12-30)


### Features

* add a QuestDB time-series workspace for order latency ([#88](https://github.com/craigh33/bothy/issues/88)) ([de63fe5](https://github.com/craigh33/bothy/commit/de63fe57fe59eada03db2f762f504b7eb7bffafa))
* add ClickHouse and Neo4j workspaces and preserve Compose dollar signs ([#94](https://github.com/craigh33/bothy/issues/94)) ([391ce4d](https://github.com/craigh33/bothy/commit/391ce4d63d4c45b006cbbe08775cca0df8401226))
* **cli:** preview workspace launches and saved inventory offline ([#70](https://github.com/craigh33/bothy/issues/70)) ([82307c7](https://github.com/craigh33/bothy/commit/82307c76403419867c3769e9ad249f11a382dd7b))
* **cloud:** run Google Cloud and Azure Storage emulators in Bothy ([#52](https://github.com/craigh33/bothy/issues/52)) ([3745fd4](https://github.com/craigh33/bothy/commit/3745fd4b6d1e2c8d25885f347e3f0e62cff9bb8f))
* **cluster:** run Bothy on existing Kubernetes contexts ([#53](https://github.com/craigh33/bothy/issues/53)) ([f8a1873](https://github.com/craigh33/bothy/commit/f8a18738a54e7c525d3c2cd86888622245324f0b))
* connect to team workloads and patch development environments ([#74](https://github.com/craigh33/bothy/issues/74)) ([3b834a9](https://github.com/craigh33/bothy/commit/3b834a9ac130cc63c4df920a287a7b74f1e987bd))
* deploy pinned CI artifacts and run named Skaffold pipelines ([#75](https://github.com/craigh33/bothy/issues/75)) ([b6c8685](https://github.com/craigh33/bothy/commit/b6c8685ba0573ee02e67ae5b0ed5e818037170d6))
* **deps:** use PostgreSQL 19 for new volumes and retain 16 for existing data ([#37](https://github.com/craigh33/bothy/issues/37)) ([892cc92](https://github.com/craigh33/bothy/commit/892cc92e78a06a0858e07fd2d3221306daa3eed9))
* **desktop:** add Workspace, Library, Console and portable display settings ([#67](https://github.com/craigh33/bothy/issues/67)) ([9ed2bbb](https://github.com/craigh33/bothy/commit/9ed2bbba9e4fc26115388194acfc1ba3901aaaff))
* **desktop:** manage Bothy workspaces on macOS and Linux ([#58](https://github.com/craigh33/bothy/issues/58)) ([a189569](https://github.com/craigh33/bothy/commit/a189569d35270328a63656746db4e408af6fe97b))
* **desktop:** sign and notarize macOS releases for Homebrew ([#59](https://github.com/craigh33/bothy/issues/59)) ([1541dff](https://github.com/craigh33/bothy/commit/1541dff80f8bd8f9833fbb1fc5b6d9181ffd3539))
* import local SNS topics and SQS subscriptions from infrastructure exports ([#93](https://github.com/craigh33/bothy/issues/93)) ([8b7fceb](https://github.com/craigh33/bothy/commit/8b7fceb3253910f6ed7a666b4308964f2f5dfb3f))
* keep private workspace URLs available through dev rebuilds ([#72](https://github.com/craigh33/bothy/issues/72)) ([1c67935](https://github.com/craigh33/bothy/commit/1c67935f908134f80d68a9a400dcdaf8f18dd226))
* localise desktop commands, sessions and service details ([#65](https://github.com/craigh33/bothy/issues/65)) ([c2ad6ed](https://github.com/craigh33/bothy/commit/c2ad6edb562a699d9abd7689d2f4567f31ff401f))
* open team links and review private previews across Bothy clients ([#77](https://github.com/craigh33/bothy/issues/77)) ([694a541](https://github.com/craigh33/bothy/commit/694a541119640d94fdc08c7bf1052fbf908ad091))
* provision local Google and Azure resources from projects and exports ([#83](https://github.com/craigh33/bothy/issues/83)) ([1f1d8f8](https://github.com/craigh33/bothy/commit/1f1d8f8213889d36f3be0652d5781ef771e13d80))
* replay local function fixtures in Docker Compose ([#86](https://github.com/craigh33/bothy/issues/86)) ([f81a84f](https://github.com/craigh33/bothy/commit/f81a84f41538f5c098bf31ab819ef463c19e88c6))
* review Docker Compose workspaces offline ([#81](https://github.com/craigh33/bothy/issues/81)) ([8844f7c](https://github.com/craigh33/bothy/commit/8844f7c6b650713264ccb98eb08e2913e21e730f))
* review local agent launches and share verified workspace status ([#73](https://github.com/craigh33/bothy/issues/73)) ([a529574](https://github.com/craigh33/bothy/commit/a529574c161ab4d9d17958c0a1839ecc2e384afd))
* review Terraform, OpenTofu and Pulumi exports offline ([#80](https://github.com/craigh33/bothy/issues/80)) ([5341d12](https://github.com/craigh33/bothy/commit/5341d1232d05b41ce113925c4eb706e8fcdd3253))
* run an authenticated MongoDB replica set or link an existing database ([#76](https://github.com/craigh33/bothy/issues/76)) ([64c37dd](https://github.com/craigh33/bothy/commit/64c37dd04e4ca4ddf8a3ada35966eef02b759e6b))
* run isolated Docker Compose workspaces ([#82](https://github.com/craigh33/bothy/issues/82)) ([404a9f3](https://github.com/craigh33/bothy/commit/404a9f30e0a2c3a017483f98fe18923495b9dc15))
* share workspace defaults with reviewed YAML presets ([#78](https://github.com/craigh33/bothy/issues/78)) ([db05894](https://github.com/craigh33/bothy/commit/db0589477b72b7c5106120f5f72aa08e52c0e723))
* trigger local functions from SQS, Pub/Sub and Azure queues ([#87](https://github.com/craigh33/bothy/issues/87)) ([0e25c5e](https://github.com/craigh33/bothy/commit/0e25c5e7b47a1de570e42c57c3eb3da4429ecadb))
* **tui:** add a command palette backed by a shared Go client ([#57](https://github.com/craigh33/bothy/issues/57)) ([f5f05cd](https://github.com/craigh33/bothy/commit/f5f05cdc28ee19278ff464880276318c3994b05b))
* **tui:** manage workspace lifecycle and config watching ([#56](https://github.com/craigh33/bothy/issues/56)) ([519b543](https://github.com/craigh33/bothy/commit/519b54364778a1a14613c3e9c08788e7e3f44ea1))
* **tui:** manage workspace service switches from the dashboard ([#55](https://github.com/craigh33/bothy/issues/55)) ([c5d9bd5](https://github.com/craigh33/bothy/commit/c5d9bd5ce015bc143a7d987984da0e79b5d45df1))
* use .bothy for project and personal settings ([#79](https://github.com/craigh33/bothy/issues/79)) ([feb5b2c](https://github.com/craigh33/bothy/commit/feb5b2ce462220ec80f2ced1061625e327780991))
* wait for verified workspace readiness ([#71](https://github.com/craigh33/bothy/issues/71)) ([730e594](https://github.com/craigh33/bothy/commit/730e594a5a2bfdd7d19415f822087541fab07b81))
* **workspace:** switch services and watch configuration changes ([#54](https://github.com/craigh33/bothy/issues/54)) ([9e870c5](https://github.com/craigh33/bothy/commit/9e870c52082bb8af9d00e162086c99d1de35b94a))


### Bug Fixes

* bound the expanded size of Lambda ZIP artifacts ([#30](https://github.com/craigh33/bothy/issues/30)) ([1d16913](https://github.com/craigh33/bothy/commit/1d169136e895d36a74c2d61b8342372ff2e596e2))
* **deps:** use PostgreSQL 17 with matching PostGIS 3.5 binaries ([#38](https://github.com/craigh33/bothy/issues/38)) ([b29c157](https://github.com/craigh33/bothy/commit/b29c15799b853188f1c3cfdbd0a3ffcfe6668997))
* **desktop:** avoid a startup crash when no monitor is available ([#63](https://github.com/craigh33/bothy/issues/63)) ([a40835b](https://github.com/craigh33/bothy/commit/a40835b688b8e4f9d81038d04ce5c6366315bf7c))
* **helm:** validate local source choices before saving ([#49](https://github.com/craigh33/bothy/issues/49)) ([b41ffcc](https://github.com/craigh33/bothy/commit/b41ffccccf67b808454e1868e02650efcc01ef9c))
* install Bothy runtime tools with Homebrew ([#95](https://github.com/craigh33/bothy/issues/95)) ([48e7056](https://github.com/craigh33/bothy/commit/48e7056260c7a6570b096239f0c3b20281287585))
* organise desktop features and isolate workspace state ([#61](https://github.com/craigh33/bothy/issues/61)) ([6263d9d](https://github.com/craigh33/bothy/commit/6263d9d16a85da69cb17dacde3e2025923be1496))
* **postgres:** match the server to the stored database version ([#47](https://github.com/craigh33/bothy/issues/47)) ([9237941](https://github.com/craigh33/bothy/commit/9237941d5f4a4521883de8c528e4950f49815d5b))
* read PostgreSQL volume versions from completed probes ([#85](https://github.com/craigh33/bothy/issues/85)) ([f9420af](https://github.com/craigh33/bothy/commit/f9420af80e683e76a89e5ce4f52c4c576cb5487a))
* retry Compose network cleanup after removing containers ([#84](https://github.com/craigh33/bothy/issues/84)) ([db4e246](https://github.com/craigh33/bothy/commit/db4e24683718fe386386417c95a0dc99cc29d45a))
* separate service health from edits and recheck watched saves ([#66](https://github.com/craigh33/bothy/issues/66)) ([71aa6fb](https://github.com/craigh33/bothy/commit/71aa6fbb9598c075aad03c1fa3980b78ed200353))
* stop dev on termination and reject stale TUI actions ([#60](https://github.com/craigh33/bothy/issues/60)) ([aad02b9](https://github.com/craigh33/bothy/commit/aad02b98b96db64624b3a967682517d427d6f795))
* **workspace:** isolate unreadable state and protect shared aliases and ports ([#48](https://github.com/craigh33/bothy/issues/48)) ([4abe57d](https://github.com/craigh33/bothy/commit/4abe57d08ad90dba1ec69fc3d1c28cdb3063f82e))
* **workspace:** keep the cleanup target through failed launches ([#51](https://github.com/craigh33/bothy/issues/51)) ([a4ab6d9](https://github.com/craigh33/bothy/commit/a4ab6d928957c8f2d09923d97ff108001d82d4f1))
* **workspace:** protect retained data when a checkout path is reused ([#69](https://github.com/craigh33/bothy/issues/69)) ([9d70762](https://github.com/craigh33/bothy/commit/9d70762ebb9e8dbf9d16d8b441638f98e6c9741b))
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
