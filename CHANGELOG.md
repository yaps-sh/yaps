# Changelog

## [0.9.0](https://github.com/yaps-sh/yaps/compare/v0.8.0...v0.9.0) (2026-12-22)


### Features

* add /healthz and a Docker health check ([#44](https://github.com/yaps-sh/yaps/issues/44)) ([5419182](https://github.com/yaps-sh/yaps/commit/54191829d2b1ccd5fd7fbc9857ac7f0bbe3eb7c0))
* add a changelog page ([#49](https://github.com/yaps-sh/yaps/issues/49)) ([fefacba](https://github.com/yaps-sh/yaps/commit/fefacbaed7dad1d8210f1f90a5ae4300bff7feae))
* **docker:** move the working directory from /data to /app ([#45](https://github.com/yaps-sh/yaps/issues/45)) ([2014b00](https://github.com/yaps-sh/yaps/commit/2014b007e5cf9551e48a65d65484907a81d61e06))
* link to specific lines in a paste ([#50](https://github.com/yaps-sh/yaps/issues/50)) ([df71cce](https://github.com/yaps-sh/yaps/commit/df71cce83b9fca0213573a09d2c7f9744a22f9a9))
* make the listen address configurable ([#43](https://github.com/yaps-sh/yaps/issues/43)) ([80f27ec](https://github.com/yaps-sh/yaps/commit/80f27eca75e53b1234d05c52ab5572c1d7daecd3))
* match the preview image to the new design ([#51](https://github.com/yaps-sh/yaps/issues/51)) ([53ac20e](https://github.com/yaps-sh/yaps/commit/53ac20e2e2d6dd433443d68c730c9e5d3033cb64))
* rate limit paste creation ([#42](https://github.com/yaps-sh/yaps/issues/42)) ([8602887](https://github.com/yaps-sh/yaps/commit/86028879ba442269e1f48721fe38cf5ff067a4d1))
* send security headers on every response ([#48](https://github.com/yaps-sh/yaps/issues/48)) ([3f09220](https://github.com/yaps-sh/yaps/commit/3f092200991125cc5a1c89901f70e568e55ddbc3))


### Bug Fixes

* scroll the window on the paste page instead of the code box ([#40](https://github.com/yaps-sh/yaps/issues/40)) ([71fadd6](https://github.com/yaps-sh/yaps/commit/71fadd62296d67c70030f88b120c91e88875895b))
* stop guessing the language of a paste ([#46](https://github.com/yaps-sh/yaps/issues/46)) ([bd9d178](https://github.com/yaps-sh/yaps/commit/bd9d178f1cbd13214de639172704e28cc19d1cae))
* validate paste size, expiry, language and filename properly ([#47](https://github.com/yaps-sh/yaps/issues/47)) ([ea7375c](https://github.com/yaps-sh/yaps/commit/ea7375ceb0b09902a5d667e577d6e030d7f860b7))

## [0.8.0](https://github.com/yaps-sh/yaps/compare/v0.7.1...v0.8.0) (2026-12-22)


### Features

* redesign the web interface ([#38](https://github.com/yaps-sh/yaps/issues/38)) ([19a8f2e](https://github.com/yaps-sh/yaps/commit/19a8f2e6e8bfdd4c008b5ad36b7da8a7ae56eda4))

## [0.7.1](https://github.com/yaps-sh/yaps/compare/v0.7.0...v0.7.1) (2026-12-05)


### Bug Fixes

* **build:** pin templ and sqlc as go tools ([#35](https://github.com/yaps-sh/yaps/issues/35)) ([4504304](https://github.com/yaps-sh/yaps/commit/45043048599a4514e9705100dae13f48c1a0dd84))

## [0.7.0](https://github.com/yaps-sh/yaps/compare/v0.6.0...v0.7.0) (2026-12-05)


### Features

* redesign the OG image as a window card ([#32](https://github.com/yaps-sh/yaps/issues/32)) ([6ea09f1](https://github.com/yaps-sh/yaps/commit/6ea09f1b77420ace6368e79862657eef732acd62))
* self-host fonts and make the site name configurable ([#30](https://github.com/yaps-sh/yaps/issues/30)) ([8401cd4](https://github.com/yaps-sh/yaps/commit/8401cd411cb1f5a0bc6fda99a8b8eaf9f3401980))
* show paste expiry and let users pick it ([#24](https://github.com/yaps-sh/yaps/issues/24)) ([4dcc8ff](https://github.com/yaps-sh/yaps/commit/4dcc8ff4baa8fd1582afd63b7f24cad1d7b7f2c4)), closes [#13](https://github.com/yaps-sh/yaps/issues/13)
* use lowercase, unambiguous paste IDs ([#33](https://github.com/yaps-sh/yaps/issues/33)) ([6c3886c](https://github.com/yaps-sh/yaps/commit/6c3886cf45172cce578ee05c8818f23c9194954a))


### Bug Fixes

* don't exit on startup when the GitHub version check fails ([#27](https://github.com/yaps-sh/yaps/issues/27)) ([b6976a8](https://github.com/yaps-sh/yaps/commit/b6976a8c445bd1ec5d2755c4c55a87375e1ad60c))
* make burn-after-read show a paste exactly once ([#29](https://github.com/yaps-sh/yaps/issues/29)) ([9309877](https://github.com/yaps-sh/yaps/commit/9309877551cd35ba6881ee6e9b8712590d24afe0))
* make language search case-insensitive and rank results ([#23](https://github.com/yaps-sh/yaps/issues/23)) ([374c0a4](https://github.com/yaps-sh/yaps/commit/374c0a4343e63fc7fba190f10377ddfdb54a7900)), closes [#7](https://github.com/yaps-sh/yaps/issues/7)


### Performance Improvements

* serve paste views from the read pool and batch view counts ([#28](https://github.com/yaps-sh/yaps/issues/28)) ([647fb2e](https://github.com/yaps-sh/yaps/commit/647fb2e3e5adf44cc548e5e99b5683936b31e005))

## [0.6.0](https://github.com/yaps-sh/yaps/compare/v0.5.0...v0.6.0) (2026-08-13)


### Features

* add better cache control ([91ac550](https://github.com/yaps-sh/yaps/commit/91ac550422113ce084d3d4152b187d255e9e16c6)), closes [#12](https://github.com/yaps-sh/yaps/issues/12)
* add compression middleware ([bb82193](https://github.com/yaps-sh/yaps/commit/bb821932d512a0fbca289280b65cbe16f90b0759)), closes [#11](https://github.com/yaps-sh/yaps/issues/11)
* add OG images and metadata ([#19](https://github.com/yaps-sh/yaps/issues/19)) ([8337e99](https://github.com/yaps-sh/yaps/commit/8337e990082ed87b4fe425bc456ab113bc611efe))
* add wrap toggle ([ff5b08a](https://github.com/yaps-sh/yaps/commit/ff5b08a14381554e43697988b711cd60cecb124c)), closes [#15](https://github.com/yaps-sh/yaps/issues/15)


### Bug Fixes

* listen for shortcuts on entire page, not just text area ([82dfd66](https://github.com/yaps-sh/yaps/commit/82dfd663a744087790555d8b5efcab8cad451cb1)), closes [#16](https://github.com/yaps-sh/yaps/issues/16)

## [0.5.0](https://github.com/yaps-sh/yaps/compare/v0.4.0...v0.5.0) (2026-08-13)


### Features

* add build info and version checking functionality ([cfaf53d](https://github.com/yaps-sh/yaps/commit/cfaf53d2ee62f6000d50a42fae2c1b97cd16ab6b))
* add burn after read ([adcceb0](https://github.com/yaps-sh/yaps/commit/adcceb004309609ba85f2b4eda4e1f538c4e31a8))

## [0.4.0](https://github.com/yaps-sh/yaps/compare/v0.3.0...v0.4.0) (2026-08-13)


### Features

* add client IP header middleware ([#8](https://github.com/yaps-sh/yaps/issues/8)) ([52f966d](https://github.com/yaps-sh/yaps/commit/52f966df83641b1f1410055f950247ab1d1b8dc5))

## [0.3.0](https://github.com/yaps-sh/yaps/compare/v0.2.0...v0.3.0) (2026-08-12)


### Features

* add expired paste reaper functionality ([9ddc54a](https://github.com/yaps-sh/yaps/commit/9ddc54a305b72e651c57e6f9887145fe93ca3460))

## [0.2.0](https://github.com/yaps-sh/yaps/compare/v0.1.0...v0.2.0) (2026-08-12)


### Features

* add about page ([a308e77](https://github.com/yaps-sh/yaps/commit/a308e77eb4361300ce9d1a05e23a16f427ca6eb3))
* add robots.txt ([fad3a7d](https://github.com/yaps-sh/yaps/commit/fad3a7d34391acda0bfa45c2e8502744727a2315))

## [0.1.0](https://github.com/yaps-sh/yaps/compare/yaps-v0.0.1...yaps-v0.1.0) (2026-08-12)


### Features

* initial yaps.sh source ([#1](https://github.com/yaps-sh/yaps/issues/1)) ([e6b64da](https://github.com/yaps-sh/yaps/commit/e6b64da3df6fe54bad2af4890dbc0b7c6b42c731))
