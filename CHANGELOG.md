# Changelog

## [0.5.0](https://github.com/SpyrosGeo/trails/compare/v0.4.1...v0.5.0) (2026-12-29)


### Features

* the target picker offers the last used target first ([#18](https://github.com/SpyrosGeo/trails/issues/18)) ([62d2fcb](https://github.com/SpyrosGeo/trails/commit/62d2fcbbeb7b8429894d66fd898608b93b69d895))

## [0.4.1](https://github.com/SpyrosGeo/trails/compare/v0.4.0...v0.4.1) (2026-12-28)


### Bug Fixes

* a merged pull request no longer keeps showing as open ([#16](https://github.com/SpyrosGeo/trails/issues/16)) ([2c239c0](https://github.com/SpyrosGeo/trails/commit/2c239c05e9b1518b6e7a39a7584dca08581532a3))

## [0.4.0](https://github.com/SpyrosGeo/trails/compare/v0.3.1...v0.4.0) (2026-12-24)


### Features

* the list refreshes on its own and shows its age ([#14](https://github.com/SpyrosGeo/trails/issues/14)) ([48ac1e6](https://github.com/SpyrosGeo/trails/commit/48ac1e68ec3356b3053da4ea44746ca609195004))

## [0.3.1](https://github.com/SpyrosGeo/trails/compare/v0.3.0...v0.3.1) (2026-12-21)


### Bug Fixes

* get_attachment returns the image scaled to 2000px, not Jira's 200px thumbnail ([#12](https://github.com/SpyrosGeo/trails/issues/12)) ([68330e2](https://github.com/SpyrosGeo/trails/commit/68330e2a8c53ac8a42a521ab1ad87a47203bb74b))

## [0.3.0](https://github.com/SpyrosGeo/trails/compare/v0.2.0...v0.3.0) (2026-12-19)


### Features

* Windows installer ([#9](https://github.com/SpyrosGeo/trails/issues/9)) ([a4d5e08](https://github.com/SpyrosGeo/trails/commit/a4d5e08a37317680f6e5f3154623e47f3a2d8727))

## [0.2.0](https://github.com/SpyrosGeo/trails/compare/v0.1.1...v0.2.0) (2026-12-19)


### Features

* Windows builds ([226936b](https://github.com/SpyrosGeo/trails/commit/226936b82e9fc452557b789c06fa29046f633a7a))

## [0.1.1](https://github.com/SpyrosGeo/trails/compare/v0.1.0...v0.1.1) (2026-12-19)


### Bug Fixes

* drafts until builds attach, partial ticket_branches, clearer login and setup errors ([1ef5cdc](https://github.com/SpyrosGeo/trails/commit/1ef5cdcade25eed67c41524ae433391ebf6b37cb))
* GoReleaser publishes the release-please draft, no false mismatch without PRs ([e750ba5](https://github.com/SpyrosGeo/trails/commit/e750ba5059fbfd206781c6ed6e9e1389772dba8b))

## 0.1.0 (2026-12-19)


### Features

* cursor follows its row, y asks which branch, safe actions skip the busy lock ([1344124](https://github.com/SpyrosGeo/trails/commit/1344124e9028974c5d223ac6f9b47d65c1f7d6b4))
* Go TUI listing in-progress Jira tickets with Bitbucket branches ([ce700d8](https://github.com/SpyrosGeo/trails/commit/ce700d8fc4e931cd89cddc0508de7292962afdd0))
* group tickets by status, show merge info, open in browser ([124cb5d](https://github.com/SpyrosGeo/trails/commit/124cb5ddc1743e6aaa0a9d1f56bcf059f1c1fa0c))
* herdr plugin keeps branch-tui running in a tickets workspace ([096a4cc](https://github.com/SpyrosGeo/trails/commit/096a4cc65774f3c1ac2993d41acf24b17bf1f5f9))
* hide a ticket's branches and draw group titles as divider lines ([0f1dc15](https://github.com/SpyrosGeo/trails/commit/0f1dc15590519e24f4785158af3ddbafe6ab9c7e))
* mcp subcommand serves ticket text, attachments and branches to Claude ([03cf11e](https://github.com/SpyrosGeo/trails/commit/03cf11e470ed3c546f30a065cf5eb858c1884906))
* merge columns, type-to-search pickers, row-aware footer, sectioned help ([80c2281](https://github.com/SpyrosGeo/trails/commit/80c2281185523405f24659cafeb25367c5750fe2))
* n opens Bitbucket's create-branch page for the ticket ([59d1ded](https://github.com/SpyrosGeo/trails/commit/59d1ded9a73e59d9a9fcc9661855f443b5e64ca0))
* picker, busy state, Bitbucket links and copy key/summary ([1eccb20](https://github.com/SpyrosGeo/trails/commit/1eccb20aa95bcb19ba2f589b7a50a3c54610e37d))
* picker, busy state, Bitbucket links and copy key/summary ([a4ca0a5](https://github.com/SpyrosGeo/trails/commit/a4ca0a5e37926f071c72f483f2301c34c45a50d5))
* rename to trails, with an installer, setup and automated releases ([03cf11e](https://github.com/SpyrosGeo/trails/commit/03cf11e470ed3c546f30a065cf5eb858c1884906))
* show image and hidden link URLs in the ticket popup ([3a9ac56](https://github.com/SpyrosGeo/trails/commit/3a9ac56675458563ea9e9ea66f465e74ff338010))
* show ticket description and comments in a popup ([8dfa1ff](https://github.com/SpyrosGeo/trails/commit/8dfa1ff74509668c3bf418009b90dd4276cd7519))
* show tickets and their branches in two panes ([264c119](https://github.com/SpyrosGeo/trails/commit/264c119ddf3da8bd21b5fa6b26585436c5b85f8b))
* status categories order groups, mismatch marks, finished branches, merge filter terms ([3515e2e](https://github.com/SpyrosGeo/trails/commit/3515e2e78c9c6a7a9c198664002f745e9ba85765))
* transition, assign and open PR to target branch ([f761ae9](https://github.com/SpyrosGeo/trails/commit/f761ae937b44b314bdb58e04d425bfd571b86999))
* tree-style h/l, enter opens the popup, Y copy menu, actions inside the popup ([b81069e](https://github.com/SpyrosGeo/trails/commit/b81069ef44527f5cc486aee537270d30f324171d))


### Bug Fixes

* image URLs open in the browser instead of downloading ([19ae75e](https://github.com/SpyrosGeo/trails/commit/19ae75e67f15af1e11f6a7e3483730872c7ac507))
* keep the open picker, align @/! filters with merge columns, refuse ambiguous keymaps ([5164766](https://github.com/SpyrosGeo/trails/commit/5164766ad79c43f2da7447b5522d72b221041247))
* open URLs on WSL via rundll32 instead of explorer.exe ([223776c](https://github.com/SpyrosGeo/trails/commit/223776cb281496bea6a43555d2b1a6844b99486f))
* resolve unnamed files, glued cards and repeated link URLs ([12c8fe7](https://github.com/SpyrosGeo/trails/commit/12c8fe7e8ff2b185c4379d8425b1f570e8637e1f))
