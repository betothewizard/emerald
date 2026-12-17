# Releasing emerald

1. Update `CFBundleShortVersionString` in `menubar/Info.plist` and increase `CFBundleVersion`. Sparkle compares the build number.
2. Land the change on `main`. Check that CI passed for the commit you want to ship.
3. Create a stable tag matching the version and push it. For example, for version 0.1.0 run `git tag v0.1.0` and `git push origin v0.1.0`.

The [release workflow](../.github/workflows/release.yml) checks that the commit is on `main` and both numbers exceed previous stable releases. An Apple Silicon runner builds and tests the app, then signs and verifies the update. A separate job publishes the DMG, SHA-256 checksum and signed `appcast.xml` together. Only this job has write access to repository contents.

The [feed URL](https://github.com/betothewizard/emerald/releases/latest/download/appcast.xml) points to the latest stable release. Downloads use a versioned URL. Users of builds without Sparkle need a one-time manual upgrade.

## Signing

The GitHub environment `release` allows only tags matching `v*`. Its `SPARKLE_PRIVATE_KEY` secret contains the Sparkle key exported from Keychain. Only the signing step receives it. Restrict who can create release tags to trusted maintainers. A tag can select a different workflow.

For local verification, run `./scripts/menubar --dmg`, then `./scripts/appcast` on the signing Mac. The latter uses the Keychain account named after the bundle identifier. Rebuilding the DMG or editing the feed requires signing again.

Keep a secure backup of the private key outside the repository. The app pins its public key and requires signed feeds bound to its bundle identifier. Losing the key can require users to reinstall manually. Forks should change the bundle identifier, signing key and GitHub URLs before distributing updates. See [Sparkle’s signing guide](https://sparkle-project.org/documentation/).
