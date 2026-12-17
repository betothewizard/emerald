# Signing updates

The Apple Silicon DMG includes Sparkle. Source builds omit it so a release cannot replace a developer’s local changes. The updater stays off in demo mode.

1. In `menubar/Info.plist`, set `CFBundleShortVersionString` to the release version and increase `CFBundleVersion` for every new release. Sparkle compares the build number.
2. On the signing Mac, run `./scripts/menubar --dmg`, then `./scripts/appcast`. The latter uses the Sparkle signing key stored in Keychain under the bundle identifier. It verifies the signed feed, release URL, build number and DMG signature.
3. Attach the DMG, its `.sha256` file and `appcast.xml` from `build/` to the same GitHub release. Use a tag such as `v0.1.0` and mark it as the latest stable release. Rebuilding the DMG or editing the feed requires signing again.

The [feed URL](https://github.com/betothewizard/emerald/releases/latest/download/appcast.xml) resolves once a stable release carries the feed. Downloads use a versioned URL. A build without Sparkle needs a one-time manual upgrade.

Keep a secure backup of the private key outside the repository. The app pins its public key and requires signed feeds bound to its bundle identifier. Losing the key can require users to reinstall manually. A fork distributing its own updates should change the bundle identifier, signing key and GitHub URLs before shipping. See [Sparkle’s signing guide](https://sparkle-project.org/documentation/).
