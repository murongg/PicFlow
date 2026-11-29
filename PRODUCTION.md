# Build and release PicFlow

This guide covers local verification, GitHub releases, and application data.

## Verify a local checkout

Use the Go toolchain declared in [go.mod](go.mod). Run these commands from the
repository root. `actionlint` is used for GitHub Actions workflow changes.

```sh
CGO_ENABLED=0 go test -count=1 ./...
CGO_ENABLED=0 go vet ./...
actionlint .github/workflows/ci.yml .github/workflows/release.yml
```

### Build on Apple Silicon

Build the CLI from the MyGo version in `go.mod`, then create and open the app
bundle for local testing.

```sh
go mod download github.com/egoist/mygo
mygo_dir=$(go list -m -f '{{.Dir}}' github.com/egoist/mygo)
mygo_cli="$PWD/build/bin/mygo"
mkdir -p build/bin
(cd "$mygo_dir" &&
  CGO_ENABLED=0 go build -trimpath -buildvcs=false -o "$mygo_cli" ./cmd/mygo)
CGO_ENABLED=0 "$mygo_cli" build -platform darwin/arm64 \
  -o build/macos-arm64 -skip-dmg -skip-notarize
open build/macos-arm64/darwin-arm64/PicFlow.app
```

Use a test host and synthetic images for upload checks. Verify the relevant
entry point, queue status, copied link, and history after restart. For tray
changes, verify the panel, upload indicator, and quit action on macOS.

## Publish a GitHub release

[CI](.github/workflows/ci.yml) runs on pull requests, pushes to `main`, and
manual dispatch. It runs Go checks and tests on macOS, then builds for macOS
arm64 and amd64, Windows x64, and Linux x64.

Configure [macOS signing](#configure-macos-signing) and
[update signing](#configure-online-updates) before pushing a release tag.

1. Update `version` in [mygo.json](mygo.json) and push the versioned commit.
2. Tag that commit with `v` followed by the version in the configuration. For
   example, run the following commands for `0.1.0`.

   ```sh
   git tag v0.1.0
   git push origin v0.1.0
   ```

3. Review the draft created by [Release](.github/workflows/release.yml). The
   workflow runs CI, checks the tag against `mygo.json`, attaches the packages
   and `SHA256SUMS`, and uses the generated `CHANGELOG.md` as the draft's
   release notes. The changelog is also attached as a download.
4. Check the assets and notes, record platform smoke-test results, and publish
   the draft. Tags with a prerelease suffix are marked as prereleases.

| Platform | Assets |
| --- | --- |
| macOS Apple Silicon and Intel | Universal `.dmg` |
| Windows x64 | NSIS `.exe` installer |
| Linux x64 | `.deb`, `.rpm`, and `.tar.gz` |

Each platform also contributes a signed update archive and an
`update-<platform>.json` manifest.

On macOS, verify the downloaded assets from the directory containing
`SHA256SUMS`.

```sh
shasum -a 256 -c SHA256SUMS
```

On Linux, use `sha256sum -c SHA256SUMS`.

Rerunning the workflow replaces attachments on a draft. Ship fixes to a
published release under a new version. The Windows installer is unsigned.

### Preview a changelog

Run the script from the repository root with the release tags available
locally.

```sh
bash scripts/changelog.sh
bash scripts/changelog.sh v0.1.1
```

The first command shows unreleased commits since the last stable tag. The
second shows the changes for a specific tag. Stable releases include changes
from prereleases since the previous stable release. Redirect the output to
`CHANGELOG.md` to save a local copy.

### Configure macOS signing

Export a valid Developer ID Application certificate and its private key as
a password-protected `.p12` file from Keychain Access. Use an Apple Account
with access to the certificate's developer team. Create an app-specific
password for that account at [account.apple.com][apple-account].

From the repository root, add the certificate and credentials to GitHub
Actions Secrets. The last four commands prompt for their values.

```sh
base64 -i /path/to/developer-id.p12 | gh secret set MACOS_CERTIFICATE
gh secret set MACOS_CERTIFICATE_PASSWORD
gh secret set APPLE_ID
gh secret set APPLE_TEAM_ID
gh secret set APPLE_APP_PASSWORD
```

The macOS job imports the identity into a temporary runner keychain and
verifies that it belongs to `APPLE_TEAM_ID`. MyGo signs, notarizes, and
staples both the app bundle and the disk image. The job verifies both
signatures and tickets before uploading the disk image. See the
[MyGo GitHub Actions guide][signing].

### Configure online updates

The **Software update** row in **Settings** shows the installed version
and opens **Check for updates**. Eligible installations also check
automatically. The updater verifies the signed download before staging
it and prompts the user to restart. Use the system package manager for
installations it manages.

Public releases from the GitHub repository in [mygo.json](mygo.json) are
the stable update feed. Keep the signing key paired with
`updates.publicKey` in a password manager and set it as the
`MYGO_UPDATER_PRIVATE_KEY` Actions secret. A local development build
can still run without this secret.

Publish the completed draft as the latest stable release once its manifests
and archives are present. Install a build with online updates enabled before
testing an update to a newer release. Builds from the original v0.1.0 tag
need one manual installation to start using the updater.

## Locate and back up application data

| Platform | User data directory |
| --- | --- |
| macOS | `~/Library/Application Support/PicFlow` |
| Windows | `%APPDATA%\PicFlow` |
| Linux | `$XDG_CONFIG_HOME/PicFlow`, or `~/.config/PicFlow` by default |

- `library.json` stores preferences, host configuration, upload history, and
  queue records. `media/` stores local originals and thumbnails. `queue/`
  stores staged inputs and upload receipts. Keep original file paths
  accessible until file-based uploads and retries finish.
- MyGo stores host credentials in Keychain on macOS, Credential Manager on
  Windows, and Secret Service on Linux.
- In **Settings > Backup and sync**, export a password-encrypted `.pfb` file to
  migrate preferences, credentials, and history. Back up local media and
  pending queue data separately. Manage backups of uploaded objects at the
  image host.
- The local upload API is opt-in and binds to `127.0.0.1:36677`. Check an
  enabled instance with `curl -fsS http://127.0.0.1:36677/heartbeat`.

[apple-account]: https://account.apple.com/
[signing]: https://github.com/egoist/mygo/blob/v0.10.0/docs/github-actions.md#signing-and-notarizing-macos-apps
