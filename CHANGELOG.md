# Changelog

## [0.12.0](https://github.com/yaps-sh/yaps/compare/v0.11.0...v0.12.0) (2026-12-23)


### Features

* review pastes next to the list in the admin dashboard ([#65](https://github.com/yaps-sh/yaps/issues/65)) ([21a13ca](https://github.com/yaps-sh/yaps/commit/21a13ca546c32d01571c517e2ddcdbc69f660c88))


### Bug Fixes

* only show the update notice when a newer version exists ([#64](https://github.com/yaps-sh/yaps/issues/64)) ([ce534eb](https://github.com/yaps-sh/yaps/commit/ce534eb3dd42e17a0c3a94bbd1dc3c424afe27bc))
* show the size and limit when a paste is too big ([#67](https://github.com/yaps-sh/yaps/issues/67)) ([a0c303a](https://github.com/yaps-sh/yaps/commit/a0c303adc173e510efd539526f650834f23cc98e))

## [0.11.0](https://github.com/yaps-sh/yaps/compare/v0.10.0...v0.11.0) (2026-12-23)


### Features

* add the YAPS logo as the favicon ([#60](https://github.com/yaps-sh/yaps/issues/60)) ([1e8ef3a](https://github.com/yaps-sh/yaps/commit/1e8ef3a98a848f6f6fa3b9d4e998d8f571e37f2e))
* clean up leftover preview images at startup ([#59](https://github.com/yaps-sh/yaps/issues/59)) ([a3a27ce](https://github.com/yaps-sh/yaps/commit/a3a27ce2810e0b869f34aa830e79b43c750a2072))
* duplicate a paste into the editor ([#62](https://github.com/yaps-sh/yaps/issues/62)) ([e80cdfe](https://github.com/yaps-sh/yaps/commit/e80cdfe1e334f80c4df7be73bed5677a8e7d153d))
* show a generic embed for pastes that are gone ([#61](https://github.com/yaps-sh/yaps/issues/61)) ([f2785ee](https://github.com/yaps-sh/yaps/commit/f2785ee54c9e27323913f773c6b329e13b83b847))


### Bug Fixes

* store preview images next to the database ([#58](https://github.com/yaps-sh/yaps/issues/58)) ([7286b87](https://github.com/yaps-sh/yaps/commit/7286b874e88e220cf0ac53bcd7c4a381972bf605))

## [0.10.0](https://github.com/yaps-sh/yaps/compare/v0.9.0...v0.10.0) (2026-12-23)


### Features

* add accounts, private pastes and policy pages ([#55](https://github.com/yaps-sh/yaps/issues/55)) ([79a28fa](https://github.com/yaps-sh/yaps/commit/79a28fad21ad33cc14875cba798795a1cabbbe54))
* add moderation and an admin dashboard ([#57](https://github.com/yaps-sh/yaps/issues/57)) ([e7ea1d2](https://github.com/yaps-sh/yaps/commit/e7ea1d2456c5d59f6f3a53635a88fdb293b92eda))

## [0.9.0](https://github.com/yaps-sh/yaps/compare/v0.8.0...v0.9.0) (2026-12-22)


### Features

* add /healthz and a Docker health check ([#44](https://github.com/yaps-sh/yaps/issues/44)) ([8e49d42](https://github.com/yaps-sh/yaps/commit/8e49d42c10595bd847c0c7fa2ee62b2a1a5aeefe))
* add a changelog page ([#49](https://github.com/yaps-sh/yaps/issues/49)) ([fa174e0](https://github.com/yaps-sh/yaps/commit/fa174e00940615bd8dfe3bb3fbc71938a1c713ef))
* **docker:** move the working directory from /data to /app ([#45](https://github.com/yaps-sh/yaps/issues/45)) ([4b9f329](https://github.com/yaps-sh/yaps/commit/4b9f32948709db351c04f8500c2dbbca3e301229))
* link to specific lines in a paste ([#50](https://github.com/yaps-sh/yaps/issues/50)) ([e1b1a44](https://github.com/yaps-sh/yaps/commit/e1b1a447bb74f8a8db58476898eed77a657c6920))
* make the listen address configurable ([#43](https://github.com/yaps-sh/yaps/issues/43)) ([e322495](https://github.com/yaps-sh/yaps/commit/e3224955d652b662b008b15da79ecac1a56f9b0b))
* match the preview image to the new design ([#51](https://github.com/yaps-sh/yaps/issues/51)) ([80b06e4](https://github.com/yaps-sh/yaps/commit/80b06e42a9175c89e20380b20a493a8d567c4b4a))
* rate limit paste creation ([#42](https://github.com/yaps-sh/yaps/issues/42)) ([4b1a4a0](https://github.com/yaps-sh/yaps/commit/4b1a4a0d1b6340b8aa01c8bff013abae33a203eb))
* send security headers on every response ([#48](https://github.com/yaps-sh/yaps/issues/48)) ([98b4051](https://github.com/yaps-sh/yaps/commit/98b4051cb9f0c4e35bfcf43249fedce945979950))


### Bug Fixes

* scroll the window on the paste page instead of the code box ([#40](https://github.com/yaps-sh/yaps/issues/40)) ([506737e](https://github.com/yaps-sh/yaps/commit/506737e4fc7ebe647582eb3a8004e9bd845cf077))
* stop guessing the language of a paste ([#46](https://github.com/yaps-sh/yaps/issues/46)) ([b63d14a](https://github.com/yaps-sh/yaps/commit/b63d14a8dc91ad9bfc8110e89e83a3283909467d))
* validate paste size, expiry, language and filename properly ([#47](https://github.com/yaps-sh/yaps/issues/47)) ([8a34515](https://github.com/yaps-sh/yaps/commit/8a34515429ddf6affdd65f056819bb6dbec0e77e))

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
