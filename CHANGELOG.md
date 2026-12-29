# Changelog

## [1.5.0](https://github.com/ajfriesen/DashboardAssistant/compare/v1.4.0...v1.5.0) (2026-12-29)


### Features

* **core:** a SIP intercom, a doorbell camera preview and a weather clock ([#178](https://github.com/ajfriesen/DashboardAssistant/issues/178)) ([b79da31](https://github.com/ajfriesen/DashboardAssistant/commit/b79da311ba4fab10cce62de9d2b721fa1ca04693))
* **core:** a voice assistant on the device ([#161](https://github.com/ajfriesen/DashboardAssistant/issues/161)) ([7bc652b](https://github.com/ajfriesen/DashboardAssistant/commit/7bc652ba5a278f4f6c75afb3b9bb20ad1249e4f9))
* **core:** the Bluetooth proxy ([#176](https://github.com/ajfriesen/DashboardAssistant/issues/176)) ([86cde0e](https://github.com/ajfriesen/DashboardAssistant/commit/86cde0e15b17a5bda50681db381209fe8e62a779))
* **core:** the device's own screens in German ([#172](https://github.com/ajfriesen/DashboardAssistant/issues/172)) ([72816cd](https://github.com/ajfriesen/DashboardAssistant/commit/72816cdc0e21ce0462035d9614d8d6229da29486))
* **core:** the screen saver is its own window, and an Immich photo saver ([#173](https://github.com/ajfriesen/DashboardAssistant/issues/173)) ([388f3c3](https://github.com/ajfriesen/DashboardAssistant/commit/388f3c3163703854de8c9a98ff2a69dbf3011dee))
* **core:** the voice assistant needs no license ([#179](https://github.com/ajfriesen/DashboardAssistant/issues/179)) ([2689943](https://github.com/ajfriesen/DashboardAssistant/commit/2689943edb58150bd33aea41fc3b5b7d0e26d7e4))
* **core:** the voice assistant's avatar on screen during a request ([#164](https://github.com/ajfriesen/DashboardAssistant/issues/164)) ([dca46e5](https://github.com/ajfriesen/DashboardAssistant/commit/dca46e5d6155a656433abc7a7acce62d1d31642d))
* **core:** voice needs a license key, checked online with signed grants ([#170](https://github.com/ajfriesen/DashboardAssistant/issues/170)) ([4319355](https://github.com/ajfriesen/DashboardAssistant/commit/4319355c15b61215cf9f328923c3f12ef5e48263))
* **website:** the buy buttons lead to Creem's checkout ([#169](https://github.com/ajfriesen/DashboardAssistant/issues/169)) ([836c9cc](https://github.com/ajfriesen/DashboardAssistant/commit/836c9cc41df4dc88fb0ac5fdf5488c9a274c7f4b))


### Bug Fixes

* **core:** one update at a time, and say why one failed ([#159](https://github.com/ajfriesen/DashboardAssistant/issues/159)) ([17d4dea](https://github.com/ajfriesen/DashboardAssistant/commit/17d4dea12ed5fa989783e7a977ca903df7e0f4d1))
* **core:** zoom with the browser's own page zoom, so dialogs and fullscreen cards fit ([#165](https://github.com/ajfriesen/DashboardAssistant/issues/165)) ([6b75a4c](https://github.com/ajfriesen/DashboardAssistant/commit/6b75a4c7cd029f6075e18cbaea1e58a4a616ce9f))
* **deps:** update nixpkgs, the integration and pinned software ([#166](https://github.com/ajfriesen/DashboardAssistant/issues/166)) ([ea20adf](https://github.com/ajfriesen/DashboardAssistant/commit/ea20adf52a975056981c8862017bb8a994f64a09))


### Documentation

* **website:** a thank-you page for buyers of a license ([#168](https://github.com/ajfriesen/DashboardAssistant/issues/168)) ([5640c26](https://github.com/ajfriesen/DashboardAssistant/commit/5640c26252e1c86ead7d88617768f501b0d30c16))
* **website:** retake screenshots in a VM with just screenshots ([#154](https://github.com/ajfriesen/DashboardAssistant/issues/154)) ([83179f6](https://github.com/ajfriesen/DashboardAssistant/commit/83179f6d62078733b1e6d355680e51519b382d60))
* **website:** sell licenses through Creem, with pricing and license terms ([#167](https://github.com/ajfriesen/DashboardAssistant/issues/167)) ([1d2b678](https://github.com/ajfriesen/DashboardAssistant/commit/1d2b678b8c5d4272073be0ea977a1efb2b9437c5))
* **website:** the license terms are no longer marked as a draft ([#171](https://github.com/ajfriesen/DashboardAssistant/issues/171)) ([0110d30](https://github.com/ajfriesen/DashboardAssistant/commit/0110d301fe58b92a48b105727034cf7ca4741cbe))

## [1.4.0](https://github.com/ajfriesen/DashboardAssistant/compare/v1.3.1...v1.4.0) (2026-12-05)


### Features

* **core:** ship fonts for every Home Assistant language script ([#158](https://github.com/ajfriesen/DashboardAssistant/issues/158)) ([5ebb24e](https://github.com/ajfriesen/DashboardAssistant/commit/5ebb24ebd6b81966c677cec6af920c8dc214d1bf))


### Documentation

* **website:** flash from a URL, add News and German, fold the nav into About ([#130](https://github.com/ajfriesen/DashboardAssistant/issues/130)) ([869ac46](https://github.com/ajfriesen/DashboardAssistant/commit/869ac46c182bf907e15dde03ff732f58ba0941ec))
* **website:** move to Hugo with Hextra and add a newsletter ([#152](https://github.com/ajfriesen/DashboardAssistant/issues/152)) ([086257a](https://github.com/ajfriesen/DashboardAssistant/commit/086257afbbf69abdefe382cc2144ebd76b8ab75d))

## [1.3.1](https://github.com/ajfriesen/DashboardAssistant/compare/v1.3.0...v1.3.1) (2026-11-27)


### Bug Fixes

* **core:** reboot into an update instead of switching to it ([#146](https://github.com/ajfriesen/DashboardAssistant/issues/146)) ([4f534a7](https://github.com/ajfriesen/DashboardAssistant/commit/4f534a7c065ab674c0696c18336761df702533f5))
* **daemon:** ask for a restart when the Button bar predates an update ([#147](https://github.com/ajfriesen/DashboardAssistant/issues/147)) ([886c58e](https://github.com/ajfriesen/DashboardAssistant/commit/886c58e79d1f47f900579c518b44a8dba1ee8e31))
* **daemon:** retry a failed release check within a minute ([#145](https://github.com/ajfriesen/DashboardAssistant/issues/145)) ([0eec40e](https://github.com/ajfriesen/DashboardAssistant/commit/0eec40e30300f042eaeaefa273a84126a88edfd2))


### Documentation

* **website:** restart the device once after updating from 1.3.0 or earlier ([#148](https://github.com/ajfriesen/DashboardAssistant/issues/148)) ([2273fe5](https://github.com/ajfriesen/DashboardAssistant/commit/2273fe58c4081ba2fbeab15985438191a6111d75))

## [1.3.0](https://github.com/ajfriesen/DashboardAssistant/compare/v1.2.0...v1.3.0) (2026-11-26)


### Features

* **audio:** pick the device's audio output and microphone from Home Assistant (needs integration 1.2.0) ([9d2f0de](https://github.com/ajfriesen/DashboardAssistant/commit/9d2f0deffe4802f634f7350c4ae3fd21821ecd13))
* **ci:** publish images as .raw.xz so balenaEtcher flashes them directly ([#117](https://github.com/ajfriesen/DashboardAssistant/issues/117)) ([7881e9a](https://github.com/ajfriesen/DashboardAssistant/commit/7881e9ab802116e24f97dee66bcc8df46130f195))
* **daemon:** set the battery's charge thresholds from Home Assistant ([#140](https://github.com/ajfriesen/DashboardAssistant/issues/140)) ([f1ad0c3](https://github.com/ajfriesen/DashboardAssistant/commit/f1ad0c3af2fe5e655d3965c1e808d06822a57aae))
* **daemon:** set the timezone and locale from Home Assistant ([#107](https://github.com/ajfriesen/DashboardAssistant/issues/107)) ([a6ec3cc](https://github.com/ajfriesen/DashboardAssistant/commit/a6ec3ccce65a3872c5d3b5ab45169298e8883a0f))
* **kiosk:** give the screen saver its own brightness ([#137](https://github.com/ajfriesen/DashboardAssistant/issues/137)) ([55ea6ad](https://github.com/ajfriesen/DashboardAssistant/commit/55ea6ad10a96dfc5146b6628353d0072267e9bbd))
* **kiosk:** hide the button bar from Home Assistant ([#109](https://github.com/ajfriesen/DashboardAssistant/issues/109)) ([#127](https://github.com/ajfriesen/DashboardAssistant/issues/127)) ([346597c](https://github.com/ajfriesen/DashboardAssistant/commit/346597cb2ed9d25298172d041390a893e6b93c87))
* **kiosk:** reload the page from Home Assistant ([#141](https://github.com/ajfriesen/DashboardAssistant/issues/141)) ([da8f2a4](https://github.com/ajfriesen/DashboardAssistant/commit/da8f2a4e8c6a60a4dc2c29878b2b9c2380ea7672))
* **kiosk:** turn off Chromium's unused surface, ways out and prompts by policy ([#136](https://github.com/ajfriesen/DashboardAssistant/issues/136)) ([c5d7847](https://github.com/ajfriesen/DashboardAssistant/commit/c5d78470c1451c31b0129511fc5b66941cb71fa2))
* **sendspin:** replace sendspin-go with sendspin-cli. Music Assistant sees each device as a new player after the update: add it to your speaker groups again ([9d2f0de](https://github.com/ajfriesen/DashboardAssistant/commit/9d2f0deffe4802f634f7350c4ae3fd21821ecd13))


### Bug Fixes

* **kiosk:** fit the bar on the Touch Display 2 and keep its size across rotation ([#125](https://github.com/ajfriesen/DashboardAssistant/issues/125)) ([2366517](https://github.com/ajfriesen/DashboardAssistant/commit/2366517f3b5a72f40e820d207546d4068d829a76))
* **kiosk:** fit the on-screen keyboard to a portrait 1024x600 panel ([#142](https://github.com/ajfriesen/DashboardAssistant/issues/142)) ([7a1cdc1](https://github.com/ajfriesen/DashboardAssistant/commit/7a1cdc1e3126b7fcb70d43d4cbc8c1cb6b5ffd84))
* **kiosk:** rotate a USB touchscreen with the display ([#138](https://github.com/ajfriesen/DashboardAssistant/issues/138)) ([3cd6785](https://github.com/ajfriesen/DashboardAssistant/commit/3cd678555d905ba1f7063dc778f6568a795fbfac))


### Documentation

* **website:** add devices on another VLAN by address ([#139](https://github.com/ajfriesen/DashboardAssistant/issues/139)) [skip ci] ([3d01b71](https://github.com/ajfriesen/DashboardAssistant/commit/3d01b717a6c012bbfe3aa13d502604a0a50cc55e))
* **website:** point Getting Started at 1.2.0 ([#101](https://github.com/ajfriesen/DashboardAssistant/issues/101)) ([c7fa0d4](https://github.com/ajfriesen/DashboardAssistant/commit/c7fa0d418e1331cadf1a36affe3ba070dc41e09a))

## [1.2.0](https://github.com/ajfriesen/DashboardAssistant/compare/v1.1.1...v1.2.0) (2026-11-13)


### Features

* **core:** add VNC remote access, switched from Home Assistant ([#90](https://github.com/ajfriesen/DashboardAssistant/issues/90)) ([a901384](https://github.com/ajfriesen/DashboardAssistant/commit/a901384873370f9f735f2da91f92e37845b836bb))


### Bug Fixes

* **core:** draw the device-info button as an SVG, not a missing glyph ([#93](https://github.com/ajfriesen/DashboardAssistant/issues/93)) ([cbd203f](https://github.com/ajfriesen/DashboardAssistant/commit/cbd203f6c0894ad9204ef0d0149a0eb067f6ea1d))
* **core:** let updates from 1.0.0 and 1.1.x install without building on the device ([#94](https://github.com/ajfriesen/DashboardAssistant/issues/94)) ([ff061a6](https://github.com/ajfriesen/DashboardAssistant/commit/ff061a6266069369808ea4dff41f9b49f066c2ce))
* **core:** stop the VNC marker refresh from killing the bottom bar ([#91](https://github.com/ajfriesen/DashboardAssistant/issues/91)) ([5f30a03](https://github.com/ajfriesen/DashboardAssistant/commit/5f30a0355a24dd8f0bd6185bf4107986439f294a))


### Documentation

* **website:** point Getting Started at 1.1.1 ([#84](https://github.com/ajfriesen/DashboardAssistant/issues/84)) ([4494c09](https://github.com/ajfriesen/DashboardAssistant/commit/4494c09046502905ee0c0c93cbd7296222e20b23))

## [1.2.0-rc.2](https://github.com/ajfriesen/DashboardAssistant/compare/v1.2.0-rc.1...v1.2.0-rc.2) (2026-11-13)


### Bug Fixes

* **core:** draw the device-info button as an SVG, not a missing glyph ([#93](https://github.com/ajfriesen/DashboardAssistant/issues/93)) ([cbd203f](https://github.com/ajfriesen/DashboardAssistant/commit/cbd203f6c0894ad9204ef0d0149a0eb067f6ea1d))
* **core:** let updates from 1.0.0 and 1.1.x install without building on the device ([#94](https://github.com/ajfriesen/DashboardAssistant/issues/94)) ([ff061a6](https://github.com/ajfriesen/DashboardAssistant/commit/ff061a6266069369808ea4dff41f9b49f066c2ce))
* **core:** stop the VNC marker refresh from killing the bottom bar ([#91](https://github.com/ajfriesen/DashboardAssistant/issues/91)) ([5f30a03](https://github.com/ajfriesen/DashboardAssistant/commit/5f30a0355a24dd8f0bd6185bf4107986439f294a))

## [1.2.0-rc.1](https://github.com/ajfriesen/DashboardAssistant/compare/v1.1.1...v1.2.0-rc.1) (2026-11-12)


### Features

* **core:** add VNC remote access, switched from Home Assistant ([#90](https://github.com/ajfriesen/DashboardAssistant/issues/90)) ([a901384](https://github.com/ajfriesen/DashboardAssistant/commit/a901384873370f9f735f2da91f92e37845b836bb))


### Documentation

* **website:** point Getting Started at 1.1.1 ([#84](https://github.com/ajfriesen/DashboardAssistant/issues/84)) ([4494c09](https://github.com/ajfriesen/DashboardAssistant/commit/4494c09046502905ee0c0c93cbd7296222e20b23))


### Miscellaneous

* release 1.2.0-rc.1 ([33c0962](https://github.com/ajfriesen/DashboardAssistant/commit/33c096286b4310700d3c263095ab8f99d58734ee))

## [1.1.1](https://github.com/ajfriesen/DashboardAssistant/compare/v1.1.0...v1.1.1) (2026-11-11)


### Bug Fixes

* **core:** start the kiosk at Home Assistant's URL after a first pairing ([#82](https://github.com/ajfriesen/DashboardAssistant/issues/82)) ([6533664](https://github.com/ajfriesen/DashboardAssistant/commit/65336640251eb5708ed6cae70279112d140bf2d0))


### Documentation

* list each 1.1.0 change once in the changelog ([#81](https://github.com/ajfriesen/DashboardAssistant/issues/81)) ([8e543a4](https://github.com/ajfriesen/DashboardAssistant/commit/8e543a4eab7423f6e559214be68d55127d00d7a9))

## [1.1.0](https://github.com/ajfriesen/DashboardAssistant/compare/v1.0.0...v1.1.0) (2026-11-10)


### Features

* **core:** make the first page the device's home: it starts there and the Home button goes back to it. Update the Dashboard Assistant integration to 1.1.0 together with the OS ([9b6b790](https://github.com/ajfriesen/DashboardAssistant/commit/9b6b790fde005f0bac7a6bcf37bfd79dc59759eb))


### Bug Fixes

* **core:** wait for the old kiosk browser before launching a new one ([c686f2a](https://github.com/ajfriesen/DashboardAssistant/commit/c686f2af50051cf37863dd5db0cbe4884b6d59df))


### Documentation

* link the README's Integration header to the Marketplace listing ([7e98d2c](https://github.com/ajfriesen/DashboardAssistant/commit/7e98d2c25ae4ab2cc4cad1c45663a37e238ff1b2))
* **website:** bring back the USB stick for the seed file ([04f4af0](https://github.com/ajfriesen/DashboardAssistant/commit/04f4af06679923a2e548f6a77178bb6d156bfcc4))
* **website:** collapse the Pi 4 EEPROM check on Getting Started ([902f6e8](https://github.com/ajfriesen/DashboardAssistant/commit/902f6e8bba6050b426b3eb94399c4bd5c84b0652))
* **website:** install from the Marketplace, seed file per OS ([ee51500](https://github.com/ajfriesen/DashboardAssistant/commit/ee51500d18511729a093aa057e88482dc08d5bbf))
* **website:** install the integration from the Marketplace catalog ([ca8661d](https://github.com/ajfriesen/DashboardAssistant/commit/ca8661d797c4760437983bb6d83f85a6d6d7f881))
* **website:** link Home Assistant pages through My Home Assistant ([a8ad3f9](https://github.com/ajfriesen/DashboardAssistant/commit/a8ad3f9c0a8fb787e511bde66cdfc90b7229efef))
* **website:** link the 1.0.0 images from the flash page ([1a53cf9](https://github.com/ajfriesen/DashboardAssistant/commit/1a53cf952d2d71002536f8afbb9c9ed96604a4d4))
* **website:** make Getting Started one page, downloads on top ([62e872b](https://github.com/ajfriesen/DashboardAssistant/commit/62e872b16323a039d113e22e3967d361374ebf1e))
* **website:** use the official My Home Assistant badges ([da0bdbb](https://github.com/ajfriesen/DashboardAssistant/commit/da0bdbb8db0f818a9ed138f41e577d2a7f873ffd))

## [1.0.0](https://github.com/ajfriesen/DashboardAssistant/compare/v1.0.0-rc.1...v1.0.0) (2026-11-06)


### ⚠ BREAKING CHANGES

* **hardware:** a device flashed before 1.0.0 must be reflashed with the 1.0.0 image, not updated. 1.0.0 grows the FIRMWARE partition to 1 GiB and adds a `@swap` subvolume, and an update can create neither: a device updated in place would boot without its /swap mount. Don't pick 1.0.0 in the update picker on such a device.
* **core:** the admin page and its port 8099 are gone; recovery runs from the Home Assistant integration.

### Features

* **configimport:** make FIRMWARE a seed drop zone, re-import on change ([b0e31f6](https://github.com/ajfriesen/DashboardAssistant/commit/b0e31f623139890e8836148f53b7fe686b5d1158))
* **core:** add screen savers, started after idle or from Home Assistant ([d43b9d3](https://github.com/ajfriesen/DashboardAssistant/commit/d43b9d3d8b05599969d922e30f6937d9f0152c45))
* **core:** add screen savers, started after idle or from Home Assistant ([838c87a](https://github.com/ajfriesen/DashboardAssistant/commit/838c87a9a2010e331a7d3f17c0e7ae2ff9696333))
* **core:** back zram with a swap file on `@swap`, and run oomd on the Pi ([ea52772](https://github.com/ajfriesen/DashboardAssistant/commit/ea52772e036666782d8f0d86c71efc53488f0a34))
* **core:** back zram with a swap file on `@swap`, and run oomd on the Pi ([0085558](https://github.com/ajfriesen/DashboardAssistant/commit/00855580dca80263b3885da4db3bc175f5d23795))
* **core:** build every board from pinned nixos-unstable ([9c0f136](https://github.com/ajfriesen/DashboardAssistant/commit/9c0f1369947bfca25178d5354799c8ce106aa5a0))
* **core:** build every board from pinned nixos-unstable ([094f680](https://github.com/ajfriesen/DashboardAssistant/commit/094f680a233fdb5791cd3bef4e858d8ce6f8926f)), closes [#19](https://github.com/ajfriesen/DashboardAssistant/issues/19)
* **core:** carry only Wi-Fi in the seed file ([d8d15ab](https://github.com/ajfriesen/DashboardAssistant/commit/d8d15ab22c4976ae9002cecf957c9c3dfd52f33b))
* **core:** drop `ha_url` from the seed file ([6a623bc](https://github.com/ajfriesen/DashboardAssistant/commit/6a623bc1c90b0d86a8248e18cf6d7ec5a51a29b3))
* **core:** enable seed-file config import by default ([3571490](https://github.com/ajfriesen/DashboardAssistant/commit/357149074b154f8b225d14dd7dbffa749c0af083))
* **core:** keep logs, /tmp and browser caches off the SD card ([1715561](https://github.com/ajfriesen/DashboardAssistant/commit/1715561ab2c4a01f314348a2cce968fb83c9cf6e))
* **core:** make journal files NOCOW on btrfs roots ([1ca1b48](https://github.com/ajfriesen/DashboardAssistant/commit/1ca1b487d74d04b805a6b406e06e570149771fb2))
* **core:** open the TLS API port ([31ee79b](https://github.com/ajfriesen/DashboardAssistant/commit/31ee79bae254d3f873ddf2e16d9b46a72999b07a))
* **core:** page list from Home Assistant, and a Wi-Fi-only seed file ([9759a4c](https://github.com/ajfriesen/DashboardAssistant/commit/9759a4cc0a46f3a9a35a019799828142ae3917ab))
* **core:** remove the admin page, and roll back from Home Assistant ([2860e49](https://github.com/ajfriesen/DashboardAssistant/commit/2860e4956b569b91d25ffd894c6b574a48d6ed0b))
* **core:** rename the seed file's `token` key to `kiosk_token` ([6f13764](https://github.com/ajfriesen/DashboardAssistant/commit/6f13764e7125c69c944c07de5b4033f6e2b8fc1e)), closes [#18](https://github.com/ajfriesen/DashboardAssistant/issues/18)
* **core:** replace the page list in one call from Home Assistant ([d372c82](https://github.com/ajfriesen/DashboardAssistant/commit/d372c824b8bf5067a0720bcc99d06557048273eb))
* **core:** scrub btrfs roots monthly ([2689c7a](https://github.com/ajfriesen/DashboardAssistant/commit/2689c7a2cc734a71f49a1a26f97ac944710dcda9))
* **daemon:** report btrfs root filesystem health to HA ([b0898a5](https://github.com/ajfriesen/DashboardAssistant/commit/b0898a5e61ee30532c50d13bfc6c811b49966932))
* **daemon:** serve the Home Assistant API over TLS ([cb5a421](https://github.com/ajfriesen/DashboardAssistant/commit/cb5a421b9ff69dcc1c1a4816657b1083b1f2b189))
* **hardware:** 1 GiB ESP, and no ha_url in the seed file ([4dbb15f](https://github.com/ajfriesen/DashboardAssistant/commit/4dbb15f93d4e6b821ca74de49881182303f39f02))
* **hardware:** build every image from one disko GPT layout ([c07d579](https://github.com/ajfriesen/DashboardAssistant/commit/c07d5791a1a9cbf701cd9722d852545403d8fdb1))
* **hardware:** grow the ESP from 512 MiB to 1 GiB ([9d680bf](https://github.com/ajfriesen/DashboardAssistant/commit/9d680bf3aa10f5132c0c3eb775a5617cc1a64a56))
* **hardware:** ship a best-effort x86_64-unstable image ([505ff6a](https://github.com/ajfriesen/DashboardAssistant/commit/505ff6a540ba63a25b1d0ad9e10b6e5f981a4463))
* one disk layout for every board, seed drop zone and SD-card wear reduction ([234dac2](https://github.com/ajfriesen/DashboardAssistant/commit/234dac2a86d2881454d2e76b077f909d146bcd90))
* **release:** a tag produces a candidate, not a release ([4d23d01](https://github.com/ajfriesen/DashboardAssistant/commit/4d23d0135705d03e5432f0a68ffeda676eebb132)), closes [#48](https://github.com/ajfriesen/DashboardAssistant/issues/48)


### Bug Fixes

* **bench:** ask NetworkManager whether the radio joined, not `iw` ([eb8882e](https://github.com/ajfriesen/DashboardAssistant/commit/eb8882e51d05524aba76170f26638b72b8de3d25))
* **bench:** step the integration's menu, and stop multiplexing ssh ([2bf8d7d](https://github.com/ajfriesen/DashboardAssistant/commit/2bf8d7dc6adb7ae85eb969b8038e0ba547957943))
* **bench:** wait for the kiosk browser itself, and for the kiosk to settle ([98999b5](https://github.com/ajfriesen/DashboardAssistant/commit/98999b55484c201ff0cd85405f7911801f80d045))
* **core:** break the boot-killing journal-flush ordering cycle ([f2eb4f3](https://github.com/ajfriesen/DashboardAssistant/commit/f2eb4f3c701c90433790ff96c2df727d118983e1))
* **core:** declare the version file mode explicitly ([e3b0aef](https://github.com/ajfriesen/DashboardAssistant/commit/e3b0aef1056060b964ea67fb6b1328f6ad9583dc))
* **core:** drop a leftover screen saver when the daemon restarts ([4fa69cb](https://github.com/ajfriesen/DashboardAssistant/commit/4fa69cb2d170a26a1df3eea4f0031d3c7a4b6055))
* **core:** make journal files NOCOW from the first boot ([1140f19](https://github.com/ajfriesen/DashboardAssistant/commit/1140f196c67bee0284eb9423b661eda91775d6f7))
* **core:** resolve .local names, not only publish them ([da79033](https://github.com/ajfriesen/DashboardAssistant/commit/da790338a42d97be80c9e2e5c5fbf832424652df))
* **core:** start Avahi after resolvconf, so the boot HUP cannot kill it ([d05290f](https://github.com/ajfriesen/DashboardAssistant/commit/d05290f994ea781529d86e68d356328558f8dc63))
* **core:** switch off Chromium's GPU shader caches, which wrote to flash ([d858ba5](https://github.com/ajfriesen/DashboardAssistant/commit/d858ba515ca14d9d9f24fa07dad4f993f137faa1))
* **core:** switch off Chromium's GPU shader caches, which wrote to flash ([f7a2631](https://github.com/ajfriesen/DashboardAssistant/commit/f7a2631010305186dd73721fcbe26c10fa39bd7e))
* **daemon:** apply a changed Wi-Fi PSK for the currently connected SSID ([92118c1](https://github.com/ajfriesen/DashboardAssistant/commit/92118c15f667d19406c7641130785ebce2870202))
* **daemon:** filter DMI placeholders out of the model string ([544e274](https://github.com/ajfriesen/DashboardAssistant/commit/544e274b1a101b6b0ddcb32220e577fa441397b2))
* **daemon:** read root mount state from PID 1, not the service sandbox ([e6580f6](https://github.com/ajfriesen/DashboardAssistant/commit/e6580f6f1c2ef9e67a92ae0acc80ea6f50ec823d))
* **daemon:** scope the factory-reset test to its temp state dir ([9c58059](https://github.com/ajfriesen/DashboardAssistant/commit/9c58059f14d07dc61b943edcf286ff84bcdeae6f))
* **daemon:** stop duplicating Wi-Fi profiles, clear the seed hash on reset ([76c1ad6](https://github.com/ajfriesen/DashboardAssistant/commit/76c1ad6b0b564173a5095bd5659ef5fbe015cd04))
* **flake:** pick the Pi image-builder VM per build host ([dbb8f9c](https://github.com/ajfriesen/DashboardAssistant/commit/dbb8f9c67e166ea3aac9bb7157b31f0441006102))
* **hardware:** make espSize a real partition size, not a GPT end offset ([9ba33b4](https://github.com/ajfriesen/DashboardAssistant/commit/9ba33b4f174642671b68dd886f4f325df72bb380))
* **kiosk:** drop pam_lastlog2 from the login stack ([ebdd05c](https://github.com/ajfriesen/DashboardAssistant/commit/ebdd05ce3f23370b7470be01e859cb65d4ff6f92))
* **kiosk:** issue swaymsg power on twice so the panel actually wakes ([5eb28f4](https://github.com/ajfriesen/DashboardAssistant/commit/5eb28f4c0dfde0da6554331b6a7c753c4d7f05a0))
* **kiosk:** make the on-screen keyboard fit portrait outputs ([59558ee](https://github.com/ajfriesen/DashboardAssistant/commit/59558eebc9c71ac402f6085968427c7dc8174231))
* **labgrid:** escape YAML values in the bench seeder ([e24f529](https://github.com/ajfriesen/DashboardAssistant/commit/e24f529287a63b457a45cca4fb17301cb63c1b42))
* **labgrid:** make --serial reachable, stop pulling the card from under a live board ([5c72334](https://github.com/ajfriesen/DashboardAssistant/commit/5c72334fe182e1434eb02e8f1feef5652627538d))
* **labgrid:** never rmtree a user-supplied --lg-log ([46d7aac](https://github.com/ajfriesen/DashboardAssistant/commit/46d7aac27872344cc71c39b205ba9fd8089d3b24))
* **rpi:** drop ZFS support the sd-image profile smuggles in ([186849d](https://github.com/ajfriesen/DashboardAssistant/commit/186849d314ac3693cd3e9d3a757ed2ab4eb4d5ec))
* **rpi:** garbage-collect the Nix store on the Pi targets ([751d201](https://github.com/ajfriesen/DashboardAssistant/commit/751d20183a145acf571dd3e8485210d0316672fd))
* **rpi:** stop shipping build-user-owned filesystems in the btrfs images ([352e565](https://github.com/ajfriesen/DashboardAssistant/commit/352e56568375dd289bb1d638b37d42ea82d280d8))
* **seed:** stop reverting runtime.env to the baked URL on every boot ([fc55b2a](https://github.com/ajfriesen/DashboardAssistant/commit/fc55b2ab1cdbce8a8e218e75a6abd715e1d533bc))
* **update:** refuse an in-place update that would move /boot ([447d65c](https://github.com/ajfriesen/DashboardAssistant/commit/447d65c1dec60aa98316ab5b51455705fc0587bf))


### Performance

* **kiosk:** replace the animated heart with the static brand mark ([9157932](https://github.com/ajfriesen/DashboardAssistant/commit/9157932e040368a94bae9871255a025a920ba68a))
* **rpi:** skip .img.zst compression for the dev image ([7414b1f](https://github.com/ajfriesen/DashboardAssistant/commit/7414b1f94b059c380c51b7076434ddaf9460285c))
* **sendspin:** bound player memory and rate-limit its log ([61f2e4d](https://github.com/ajfriesen/DashboardAssistant/commit/61f2e4db35a71c204cdac40f2c7dbadf941177c5))


### Reverts

* journal NOCOW handling on btrfs roots ([0fe98d1](https://github.com/ajfriesen/DashboardAssistant/commit/0fe98d15feb283554a52faaaaf2c5a26a82dec93))
* journal NOCOW handling on btrfs roots, again ([e19a49f](https://github.com/ajfriesen/DashboardAssistant/commit/e19a49ffa22d6bc2a41b47252eeabc43fe96bb06))


### Documentation

* add contributing and security policies ([15e2590](https://github.com/ajfriesen/DashboardAssistant/commit/15e259071367c5e8d9c5efac7c8cd41157df97d8))
* add develeoper notes ([63cd970](https://github.com/ajfriesen/DashboardAssistant/commit/63cd9702a6658b32c223d7285ba8cd6def8f4a08))
* add developer guide and agent instructions ([7585cfb](https://github.com/ajfriesen/DashboardAssistant/commit/7585cfb037a3def2a5deba12490ba0b4bc34b81b))
* add domain glossary and architecture decision records ([b02ede7](https://github.com/ajfriesen/DashboardAssistant/commit/b02ede76d83f5fb664d62a45d4f3db8be08b2c19))
* add the kiosk performance post-mortem ([e5f1c19](https://github.com/ajfriesen/DashboardAssistant/commit/e5f1c192ead0ab3268f2ea4b1cb7f2afc5150210))
* add the PolyForm Noncommercial license ([c91669c](https://github.com/ajfriesen/DashboardAssistant/commit/c91669c28d44cc53ca24feff508ef673ac1b39ef))
* **adr:** move recovery off the admin page ([f2360c5](https://github.com/ajfriesen/DashboardAssistant/commit/f2360c5685a76d42d2851b9da66cec7ea39c4440))
* **adr:** move recovery off the admin page ([251c838](https://github.com/ajfriesen/DashboardAssistant/commit/251c8381b4dc4938e2c813b72ef2ff4a4c7b585f))
* configure the engineering agent skills ([7f77191](https://github.com/ajfriesen/DashboardAssistant/commit/7f77191afef14216273bc888a21f2bccb01d9820))
* **core:** say on the boot medium that the seed file only carries Wi-Fi ([0e741b5](https://github.com/ajfriesen/DashboardAssistant/commit/0e741b51b51712e43765d9605695715185c92a45))
* correct the license statement in the README ([981eab6](https://github.com/ajfriesen/DashboardAssistant/commit/981eab665ee976a954d05f7942ba4387d9607f00))
* document the best-effort x86_64-unstable image ([431823c](https://github.com/ajfriesen/DashboardAssistant/commit/431823c0ab932e0b19f8e4d2b2928b93df365f79))
* drop references to the removed setup wizard and portal ([d1d85ce](https://github.com/ajfriesen/DashboardAssistant/commit/d1d85cea22da1dce4e9c56004956af2707fbf8da))
* **justfile:** correct two stale recipe doc-strings ([619aa55](https://github.com/ajfriesen/DashboardAssistant/commit/619aa559bf74e5612a2158141ba2f7cf8f6c78e9))
* land domain docs and x86_64-unstable image on main ([647414d](https://github.com/ajfriesen/DashboardAssistant/commit/647414dff7abba8195fc3958524a320046f07d4f))
* make the seed file the Wi-Fi path ([a9267cc](https://github.com/ajfriesen/DashboardAssistant/commit/a9267cc70f5b3844423071d8e8dea2d325c71b1d))
* move ADRs to docs/adr ([d4897a8](https://github.com/ajfriesen/DashboardAssistant/commit/d4897a86edb7ac5cbfdfd98bbeb4fd12f033899a))
* one image format and one seed drop zone for every board ([ed2a55e](https://github.com/ajfriesen/DashboardAssistant/commit/ed2a55e81c98382db2a8f972411f9f1506bb28e6))
* **ops:** point the R2 credentials at their KeePassXC entry ([f2a3696](https://github.com/ajfriesen/DashboardAssistant/commit/f2a36962ecea5ad1f4f6b531e440a67c01268a69))
* **ops:** resolve secrets from a KeePassXC database, not pass ([9b5e2e5](https://github.com/ajfriesen/DashboardAssistant/commit/9b5e2e5bd995f41f8828fd14c04b55a9be65b247))
* publish the license and license FAQ on the site ([52b9cb7](https://github.com/ajfriesen/DashboardAssistant/commit/52b9cb7b2ddc5e60ceab63b446067e7c42deebe1))
* **README.md:** remove roadmap from readme ([30051ce](https://github.com/ajfriesen/DashboardAssistant/commit/30051ce7dddc7b407b6443fe16f07e71dbdf7c5e))
* Rearange docs ([8d78173](https://github.com/ajfriesen/DashboardAssistant/commit/8d78173d788f45fe8eb7e1743ad5f62d0c6be79d))
* reorder navidation ([320c0ea](https://github.com/ajfriesen/DashboardAssistant/commit/320c0ea7898a499c35db50116137e79157c1a93c))
* rewrite README landing section ([55d5ecf](https://github.com/ajfriesen/DashboardAssistant/commit/55d5ecf534d741c12e350a066b15acb5ddfbcf94))
* **seed:** don't promise feedback a release image can't give ([b269756](https://github.com/ajfriesen/DashboardAssistant/commit/b269756f1d25bae3bf92ccb4477430b42c2b8517))
* slim the release notes down to an Images table ([ead1878](https://github.com/ajfriesen/DashboardAssistant/commit/ead187831da26a43fc237e18094e9240303bb1dc))
* the seed file is re-read whenever it changes ([38aa7ca](https://github.com/ajfriesen/DashboardAssistant/commit/38aa7ca93359036d6963cbfa063107a56ef17650))
* update docs ([f32f57d](https://github.com/ajfriesen/DashboardAssistant/commit/f32f57d3ffcc4137d4282937ca5c2bdf11ea107d))
* **website:** add a device from discovery only ([c3f4cfb](https://github.com/ajfriesen/DashboardAssistant/commit/c3f4cfbc8c8aba145346eca137af5b9bb0444032))
* **website:** describe the screen saver and its entities ([8acaa71](https://github.com/ajfriesen/DashboardAssistant/commit/8acaa71ac0d3e1410e33592a45ec385685e5b71c))
* **website:** edit the dashboard and pages under Configure ([7969a61](https://github.com/ajfriesen/DashboardAssistant/commit/7969a61a9bb7ca78deadcdef8100150a0ca29952))
* **website:** replace the admin page with a recovery page ([d5618cd](https://github.com/ajfriesen/DashboardAssistant/commit/d5618cd808b616e22370f112bf097bc6d6f1f3ef))
* **website:** repoint the flash path boards.yml picked up ([23105e6](https://github.com/ajfriesen/DashboardAssistant/commit/23105e63acd88614b5c2ee4f14c667330e24bdd7))
* **website:** say where the ESP is on a Linux desktop ([c3f13dd](https://github.com/ajfriesen/DashboardAssistant/commit/c3f13dd07ae211aeae3718a4e82e87f2e5ed0caa))
* **website:** split the website from the developer docs ([4908b93](https://github.com/ajfriesen/DashboardAssistant/commit/4908b9385b0cdb5ec3eba8904840a0a61cdcc77f))
* **website:** split the website from the developer docs ([1c3bc82](https://github.com/ajfriesen/DashboardAssistant/commit/1c3bc82fe930a4838705e3c77d3096707a3f7314))
* **x86:** document installing from a live Linux ([0b756b1](https://github.com/ajfriesen/DashboardAssistant/commit/0b756b1a6485c3f30cae31dc7e36ae80b33938ca))


### Miscellaneous

* **hardware:** reflash a device flashed before 1.0.0, don't update it ([2a806bb](https://github.com/ajfriesen/DashboardAssistant/commit/2a806bbcb09e9b0238c1c216f6897048b5be51e4))
* release 1.0.0 ([871b566](https://github.com/ajfriesen/DashboardAssistant/commit/871b566e2fa76effb4130db94e75eb7dc45537e7))

## [1.0.0-rc.1](https://github.com/ajfriesen/DashboardAssistant/compare/v0.3.0-rc.1...v1.0.0-rc.1) (2026-09-11)


### ⚠ BREAKING CHANGES

* **rpi:** the Pi 4/5 SD images now build a btrfs root with zstd compression (the Nix store roughly halves), and U-Boot is rebuilt with btrfs read support. Devices flashed from earlier ext4 images cannot take this release in place — the update preflight guard (shipped in 0.3.0-rc.1) refuses the switch with a reflash-required message on the HA update entity. Reflash the SD card with this release's image; settings re-seed from dashboard-assistant.yaml on first boot.

### Features

* **daemon:** add check_updates endpoint to re-poll releases on demand ([f9e585e](https://github.com/ajfriesen/DashboardAssistant/commit/f9e585e742fb94e7b2816bea0bec72e4973888c2))
* **rpi:** ship btrfs+zstd root SD images ([173d369](https://github.com/ajfriesen/DashboardAssistant/commit/173d3696bc308bca0da77eb646f063a9792f2b58))

## [0.3.0-rc.1](https://github.com/ajfriesen/DashboardAssistant/compare/v0.2.1-rc.1...v0.3.0-rc.1) (2026-09-11)


### Features

* **daemon:** surface the update failure reason on the HA entity ([d5bdc96](https://github.com/ajfriesen/DashboardAssistant/commit/d5bdc96adc60014b9da1ecb0e557cfda4af3393a))
* **update:** refuse in-place updates onto a mismatched root filesystem ([23d9698](https://github.com/ajfriesen/DashboardAssistant/commit/23d9698bbe529c946d8bd4d05e1491e2cd20693d))


### Bug Fixes

* **docs:** centre the icons in the feature card tiles ([ff11887](https://github.com/ajfriesen/DashboardAssistant/commit/ff118878135cec7793afb68306bf98b025c96f8b))


### Documentation

* add Impressum and Datenschutzerklärung ([9c37881](https://github.com/ajfriesen/DashboardAssistant/commit/9c37881482882587a2915a59058486b4ea9b22f5))
* add the brand assets the site loads ([00e6344](https://github.com/ajfriesen/DashboardAssistant/commit/00e6344ceea0bb81e43e53de8794bc39acac2207))
* add the Discord invite to the footer ([9c2814d](https://github.com/ajfriesen/DashboardAssistant/commit/9c2814d15fbc04a80d38c0ebd9b8480b6c9aa646))
* add the multi-room audio card to the home page ([ceb6bb1](https://github.com/ajfriesen/DashboardAssistant/commit/ceb6bb1ddafbdf1838789f178c832e87b2a453c1))
* adopt the brand copy on the site ([0692e8a](https://github.com/ajfriesen/DashboardAssistant/commit/0692e8ad9bf609331638eb6256064f43da7b4b18))
* aim the business page at hardware manufacturers ([f84b1d4](https://github.com/ajfriesen/DashboardAssistant/commit/f84b1d4af7348bfc36ba3d6bf0933f976aef9bad))
* render the site in the brand palette ([9b8e92f](https://github.com/ajfriesen/DashboardAssistant/commit/9b8e92f2184ba62f1ad3a9fbb5d72a6e16f3d338))
* replace the site's emoji with lucide icons ([d073014](https://github.com/ajfriesen/DashboardAssistant/commit/d0730145c6c8056aa626a81c99470de492f31240))
* say what the front page is like to live with ([032b571](https://github.com/ajfriesen/DashboardAssistant/commit/032b571aec7fafe6097407da6955c4373be94b0b))
* stop the hero eyebrow repeating the headline ([ef3539b](https://github.com/ajfriesen/DashboardAssistant/commit/ef3539b17257576ffba068efb005cc32850c2290))

## [0.2.1-rc.1](https://github.com/ajfriesen/DashboardAssistant/compare/v0.2.0-rc.1...v0.2.1-rc.1) (2026-08-30)


### Documentation

* add the HACS install guide and sync pages with today's behaviour ([e00972f](https://github.com/ajfriesen/DashboardAssistant/commit/e00972f082d4a3fb0f47612b0d3fd9cf4f3d9a95))
* add the HACS install guide and sync pages with today's behaviour ([3e88caa](https://github.com/ajfriesen/DashboardAssistant/commit/3e88caa986503d7e7f95a2e5a897e2579bd3564c))

## [0.2.0-rc.1](https://github.com/ajfriesen/DashboardAssistant/compare/v0.1.0-rc.3...v0.2.0-rc.1) (2026-08-30)


### Features

* **audio:** add Sendspin multi-room audio player ([b92c0ea](https://github.com/ajfriesen/DashboardAssistant/commit/b92c0ea29b1c4be3b1c324867475a6ebf480ea87))
* **rpi5:** add a dev image with root SSH and deploy it without reflashing ([96fa83f](https://github.com/ajfriesen/DashboardAssistant/commit/96fa83f2b91bc5d292b9eb1b7e1e8bf2f844d8e8))
* **security:** move recovery off the tablet screen onto a LAN admin page ([acbabeb](https://github.com/ajfriesen/DashboardAssistant/commit/acbabeb14fb5ed1a58d509473a408bfc5f8d74c3))
* Wi-Fi onboarding, LAN admin page, and R2 image publishing ([2a95fd4](https://github.com/ajfriesen/DashboardAssistant/commit/2a95fd4722448b5364caee1d2c377139c82fe2b3))
* **wifi:** onboard a stranded device over its own access point ([e7e6d4e](https://github.com/ajfriesen/DashboardAssistant/commit/e7e6d4ef611bbc81dd79e7a31bf51628e23bfbf8))


### Bug Fixes

* **daemon:** resolve the Wi-Fi device lazily, not once at startup ([6af00d0](https://github.com/ajfriesen/DashboardAssistant/commit/6af00d0e78e2d071912af84820b5ed47d7a5f8fe))
* **kiosk:** drop DeveloperToolsAvailability, it silently kills CDP ([0531475](https://github.com/ajfriesen/DashboardAssistant/commit/05314758b9f9c7e64b413ba11b35617646a7a7db))
* **kiosk:** make auto-login wait for its preconditions, not race them ([8b81d50](https://github.com/ajfriesen/DashboardAssistant/commit/8b81d504c79534b27076134e2e2ae014db446fb2))
* **kiosk:** restore the backlight after powering the display on ([a01eb20](https://github.com/ajfriesen/DashboardAssistant/commit/a01eb203504c94934d0e6583f7a4d25347797bc2))
* **network:** let NetworkManager run wpa_supplicant ([c5ffc82](https://github.com/ajfriesen/DashboardAssistant/commit/c5ffc821998500fe293bc855c0420bf18690af81))
* **pairing:** let a preconfigured device pair with Home Assistant ([373ee53](https://github.com/ajfriesen/DashboardAssistant/commit/373ee5303847c01e572646871f298be4c3020d1e))


### Documentation

* document the Music Assistant page and the Sendspin switch ([64a45f0](https://github.com/ajfriesen/DashboardAssistant/commit/64a45f053d526d60fcb770ead92ba16d17c7b685))


### Miscellaneous

* release 0.2.0-rc.1 ([01bbb80](https://github.com/ajfriesen/DashboardAssistant/commit/01bbb807790c5070f73236f2b403205172094681))

## [0.1.0-rc.3](https://github.com/ajfriesen/DashboardAssistant/compare/v0.1.0-rc.2...v0.1.0-rc.3) (2026-08-08)


### Features

* **kiosk:** add sponsor heart button to the on-device bar ([2fb2234](https://github.com/ajfriesen/DashboardAssistant/commit/2fb223462250a7147dec2743230383363a6560a3))
* **kiosk:** orientation-aware waybar + steady heart button ([cf2a6a8](https://github.com/ajfriesen/DashboardAssistant/commit/cf2a6a807d18bcaad7cca719eef08d30098581eb))
* **pages:** default a fresh device to a homeassistant.local page ([d8b4691](https://github.com/ajfriesen/DashboardAssistant/commit/d8b469119dcca7ff549f334c166d0e30131c1dde))
* **screenshot:** capture the whole screen, not just Chromium ([181f035](https://github.com/ajfriesen/DashboardAssistant/commit/181f0357baea4257dfb04c8de997c0d92502a5f1))
* **update:** expose generation labels to Home Assistant ([c72a48e](https://github.com/ajfriesen/DashboardAssistant/commit/c72a48ea48328bb30136e35a594e060e1e59bc16))
* **update:** install any OS release from Home Assistant ([ba6364e](https://github.com/ajfriesen/DashboardAssistant/commit/ba6364e2b9707192328ca7e0ce479b093b2257a1))
* **update:** tag NixOS generations with the release version ([0e7a8db](https://github.com/ajfriesen/DashboardAssistant/commit/0e7a8dbc7064bb084b7a23339a4293f3a64ab804))


### Bug Fixes

* **daemon:** update vendorHash after dropping gorilla/websocket ([52e80a3](https://github.com/ajfriesen/DashboardAssistant/commit/52e80a317e442aceab15cdabbec3428878f339d8))


### Documentation

* add "Why" page to the About section ([fdc569f](https://github.com/ajfriesen/DashboardAssistant/commit/fdc569f8f020e38bddfb7ab9207ec904914dec04))
* add beating-heart animation to the Sponsor nav link ([d76a104](https://github.com/ajfriesen/DashboardAssistant/commit/d76a104011ea36d1c53482488e84fb970d9bc21a))
* add business & getting-started pages, split hardware support ([f9a4807](https://github.com/ajfriesen/DashboardAssistant/commit/f9a48076b871951c4ec86820a750b009a46355c1))
* add comparison + sponsor pages, drop manual token page, rename repo ([da09bbe](https://github.com/ajfriesen/DashboardAssistant/commit/da09bbec6ddc398640061a825dd9c987c3c44028))
* add landing page with tablet mockup slideshow ([42a3a1a](https://github.com/ajfriesen/DashboardAssistant/commit/42a3a1a1cde7381678d56253ae74966fbeed29d0))
* add portrait screenshot and note display rotation ([02ad111](https://github.com/ajfriesen/DashboardAssistant/commit/02ad1115531638f50251adef20ec966b32b1fc86))
* add umami analytics tracking to site ([f0a6ad6](https://github.com/ajfriesen/DashboardAssistant/commit/f0a6ad6471d663c651d651154fa8ba2376a98ce2))
* correct landing setup framing to download/flash/boot ([b8081d8](https://github.com/ajfriesen/DashboardAssistant/commit/b8081d85f0b8c8d110ed4f637a8fc62740e804c6))
* correct rollback claims to manual on-device recovery ([0e2c35e](https://github.com/ajfriesen/DashboardAssistant/commit/0e2c35eee488d84bd670b1771356a7cd0dd93657))
* fix home-page slideshow and tablet bezel ([7492e88](https://github.com/ajfriesen/DashboardAssistant/commit/7492e88d3f3b725fef17bc1bfe0b390d492eabce))
* fix unreadable primary button labels on landing page ([3468cab](https://github.com/ajfriesen/DashboardAssistant/commit/3468cab58b075a2061cfe78592462f9666566251))
* refine hero headline/lead wording and trim Why page ([a721b62](https://github.com/ajfriesen/DashboardAssistant/commit/a721b621677ef24174e278d991e70940114e09d5))
* reframe landing for users, draft installer, drop add-user steps ([a2d6546](https://github.com/ajfriesen/DashboardAssistant/commit/a2d65467fcd5c60b3c5709a4a71caae63e1060b8))
* remove How It Compares page ([3a8e829](https://github.com/ajfriesen/DashboardAssistant/commit/3a8e829d5347be97f898e2f2ff05f32c2478d673))
* repoint In Action gallery at the renamed screenshots ([b089a54](https://github.com/ajfriesen/DashboardAssistant/commit/b089a54665d012d1380d3c4a7c69d77cd52f793c))
* revise sponsor page copy ([481e43d](https://github.com/ajfriesen/DashboardAssistant/commit/481e43dfad5b83e7ef70499f6250e79e2c93ae71))
* wrap In Action screenshots in the tablet frame ([394cc7d](https://github.com/ajfriesen/DashboardAssistant/commit/394cc7d607e8c1054b4eeb742e7760592282eab6))


### Miscellaneous

* release 0.1.0-rc.3 ([46ab60d](https://github.com/ajfriesen/DashboardAssistant/commit/46ab60d403825621588d231b77dd961700f65e9b))

## [0.1.0-rc.2](https://github.com/ajfriesen/DashboardAssistant/compare/v0.1.0-rc.1...v0.1.0-rc.2) (2026-08-04)


### Miscellaneous

* release 0.1.0-rc.2 ([54648d1](https://github.com/ajfriesen/DashboardAssistant/commit/54648d1ced23f50e59870e7427ca2c087338019f))

## 0.1.0-rc.1 (2026-08-04)


### Miscellaneous

* reset version baseline and release 0.1.0-rc.1 ([9c35b2f](https://github.com/ajfriesen/DashboardAssistant/commit/9c35b2f084af76375339760a98c79f8732e9af33))

## Changelog

This file is generated from [Conventional Commit](https://www.conventionalcommits.org/)
messages by [release-please](https://github.com/googleapis/release-please). New
versions are added above automatically when a release PR is merged — write clear
commit messages rather than editing released sections by hand.

Changes are grouped by commit type (Features, Bug Fixes, …). The hardware target
is the commit **scope**, so a board's changes read as e.g. `feat(rpi5):` /
`fix(x86):`; use `daemon`/`core` (or no scope) for changes that apply everywhere.

No public release has been cut yet; the first is `0.1.0`, reached via
`0.1.0-rc.x` prereleases.
