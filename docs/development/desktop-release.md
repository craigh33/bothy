# Release Bothy Desktop on macOS

[All docs](../README.md)

Use a Mac with Xcode, [Bothy’s build dependencies](../desktop/install.md#macos) and the GitHub CLI. Run these commands from the repository root. Sign each release on this Mac. Users install the same notarised archive without Apple Developer credentials. The [CLI formula](../../Formula/bothy.rb) and the cask install separately.

## Set up the release Mac once

1. [Join the Apple Developer Program](https://developer.apple.com/programs/enroll/) with two-factor authentication. Once enrolled, find your [Team ID](https://developer.apple.com/help/glossary/team-id) under Membership details.
2. In Xcode, open **Settings → Apple Accounts**, select the team and choose **Manage Certificates → + → Developer ID Application**. The [Account Holder](https://developer.apple.com/help/account/certificates/create-developer-id-certificates/) can create the certificate. Keep its private key in Keychain.
3. Create an [app-specific password](https://support.apple.com/en-us/102654) for Bothy. Replace the two placeholders below. Enter the password at the secure prompt. Keep it out of the command, repository and build logs.

```sh
xcrun notarytool store-credentials bothy --apple-id 'APPLE_ACCOUNT_EMAIL' --team-id 'TEAM_ID'
make desktop-signing-check
```

The check finds a valid signing identity and tests access to Apple’s [notary service](https://developer.apple.com/documentation/security/customizing-the-notarization-workflow). If several identities match, run `security find-identity -v -p codesigning` and set `IDENTITY` to the chosen fingerprint. Set `NOTARY_PROFILE` to use another Keychain profile.

## Sign a stable release

After [Release Please](contributing.md#github-releases) publishes the reviewed tag, use a clean checkout of that tag. Replace `vX.Y.Z` with the released version.

```sh
export VERSION=vX.Y.Z
git fetch origin tag "$VERSION"
git switch --detach "$VERSION"
make desktop-notarize
```

Bothy builds the native app, checks the paired CLI, signs the helper and app with hardened runtime and secure timestamps, then submits a ZIP to Apple. After acceptance it staples the ticket to the app, creates a fresh ZIP and checks its signature, ticket, Gatekeeper assessment, architecture and version before generating `dist/bothy-desktop.rb`. The command leaves GitHub unchanged.

If Apple rejects the submission, use `xcrun notarytool log SUBMISSION_ID --keychain-profile bothy` to see why. Keep previous archives outside `dist/`. Bothy refuses to replace an existing ZIP.

For both architectures, repeat on the other Mac, collect both final ZIPs in one checkout’s `dist/` and run `make desktop-cask`. A single ZIP produces a cask restricted to that architecture.

## Publish the cask

Upload only the final ZIPs for this tag. The generated cask pins their SHA-256 checksums.

```sh
gh release upload "$VERSION" dist/bothy-desktop_darwin_*.zip
git fetch origin main
git switch -c "chore/bothy-desktop-$VERSION" origin/main
mkdir -p Casks
cp dist/bothy-desktop.rb Casks/bothy-desktop.rb
brew style Casks/bothy-desktop.rb
```

Submit `Casks/bothy-desktop.rb` for review. After merge, verify the published cask on a clean Mac.

```sh
brew tap craigh33/bothy https://github.com/craigh33/bothy
brew audit --cask --online craigh33/bothy/bothy-desktop
brew install --cask craigh33/bothy/bothy-desktop
open -a Bothy
```

Check that the cask installs the same [runtime tools](../tutorials/getting-started.md#install) as the CLI formula. Start a Docker engine and open a Helm project from Finder. After quitting Bothy, check that `brew uninstall --cask bothy-desktop` leaves workspace data and a separately installed CLI intact.
