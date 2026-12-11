# Cove releases and updates

Each Cove installation runs a Go node with its own SQLite database and an embedded React SPA. Release binaries check GitHub once at startup when no broker is configured. The optional broker is a separate mode of the same binary and sends release notifications to nodes that are already running. Nodes relay update information to authenticated browser tabs over their existing `/ws` connection.

## Release a version

Pull requests and pushes to `main` build the SPA and Go binary and run the Go tests on native Linux, Windows, and macOS runners for x86-64 and ARM64. Linux x86-64 also runs the race detector. Those builds are for CI validation.

Create a protected tag on a commit that passed CI. The Git tag supplies the version for the Go binary, embedded frontend distribution, GitHub Release, signed manifest, and broker. Use `v1.2.3` for a stable release or `v1.2.3-rc.1` for a prerelease. Release tags use full SemVer without build metadata. Avoid moving or reusing a release tag.

```sh
git tag -a v1.2.3 -m 'Cove v1.2.3'
git push origin refs/tags/v1.2.3
```

The workflow builds the six targets in parallel. It publishes Linux and Windows assets by default and adds macOS assets when Apple signing is configured. It signs the manifest, uploads the assets to a draft, publishes the draft, and sends an authenticated webhook when a broker URL is configured. A published release is reused on reruns so a failed notification can be retried without overwriting its assets. GitHub must serve the release and assets publicly for automatic downloads.

| Platform identifier | Artifact | Declared minimum |
| --- | --- | --- |
| `linux/x86_64` | `cove-linux-x86_64` | Linux kernel 3.2 |
| `linux/arm64` | `cove-linux-arm64` | Linux kernel 4.19 |
| `windows/x86_64` | `cove-windows-x86_64.exe` | Windows build 17763 |
| `windows/arm64` | `cove-windows-arm64.exe` | Windows build 22000 |
| `darwin/x86_64` | `cove-darwin-x86_64` | macOS 13 |
| `darwin/arm64` | `cove-darwin-arm64` | macOS 13 |

The matrix tests the runner OS versions. The declared floors are checked before an update download and follow Cove's target policy and [Go's minimum requirements](https://go.dev/wiki/MinimumRequirements). Each executable contains the SPA from the same checkout. Set the executable bit after a manual Unix download. Apple issues an online notarization ticket for the standalone macOS binaries, which cannot carry a stapled ticket. [Apple's notarization workflow](https://developer.apple.com/documentation/Security/customizing-the-notarization-workflow)

## Release signing and GitHub configuration

Generate an Ed25519 key offline. Store its 32-byte seed as 64 lowercase hex characters in the `COVE_SIGNING_SEED` secret. Put the corresponding raw 32-byte public key in the `COVE_RELEASE_PUBLIC_KEY` repository variable, also in lowercase hex. Go embeds the public key and the GitHub repository origin into release executables. Protect the release tags and the `production` environment, and keep the signing seed outside source control. Distribute a trusted bootstrap binary out of band if the release key ever needs emergency replacement.

| Setting | GitHub destination | Purpose |
| --- | --- | --- |
| `COVE_SIGNING_SEED` | `production` secret | Generates Ed25519 manifest signatures |
| `COVE_WEBHOOK_SECRET` | `production` secret | Matches the broker secret. Use at least 32 random bytes, encoded as a string |
| `COVE_RELEASE_PUBLIC_KEY` | Repository variable | Public key embedded into all release binaries |
| `COVE_BROKER_URL` | Repository variable | Optional HTTPS broker base URL |
| `MACOS_CERTIFICATE` | Repository secret | Base64-encoded Developer ID Application P12, including its private key |
| `MACOS_CERTIFICATE_PASSWORD` | Repository secret | Password for the P12 |
| `MACOS_SIGNING_IDENTITY` | Repository variable | Developer ID Application certificate name or fingerprint |
| `APPLE_ID` and `APPLE_APP_PASSWORD` | Repository secrets | Apple ID and app-specific password for notarization |
| `APPLE_TEAM_ID` | Repository variable | Apple Developer Team ID |

Publication uses GitHub Actions' job-scoped `GITHUB_TOKEN`. Set `MACOS_SIGNING_IDENTITY` and the other Apple values to include macOS artifacts. The signing jobs use repository secrets before the publish job, so restrict who may create matching tags and modify release workflows.

## Manifest and publication protocol

A release contains `SHA256SUMS`, the readable `manifest.json`, and `manifest.signed.json`. The signed file is a JSON envelope with a base64 `manifest` field containing the exact bytes of `manifest.json` and a base64 `signature` field containing their Ed25519 signature. Consumers verify the bytes before parsing or using the manifest.

The manifest carries `version`, `tag`, `channel`, `timestamp` (UTC), `commit` (full SHA), and `artifacts`. Each artifact has `os`, `arch`, `filename`, `url`, `sha256`, `size` (bytes), and `minimum_os`. Artifact URLs are derived from the release repository, tag, and platform filename. Only the pinned repository and GitHub's release CDN are accepted for downloads.

CI sends `POST /publish` with a JSON body containing `tag` and the numeric GitHub `release_id`. `X-Cove-Timestamp` is Unix seconds and `X-Cove-Signature` is the lowercase hex HMAC-SHA256 of the timestamp, a period, and the exact request body. The broker permits five minutes of clock skew. It binds the publication to the GitHub release ID, tag, draft and prerelease state, tag commit, and uploaded assets. It then verifies the signed manifest and persists the latest accepted release for its channel before broadcasting. The accepted publication is idempotent and older publications are rejected, including after a broker restart. Retries of failed validations need a fresh timestamp and signature.

To resend a published release without building or publishing again, run `gh workflow run build-release.yml --ref main -f release_tag=v1.2.3`. This sends the current published release to the configured broker.

When GitHub throttles requests or release metadata is temporarily unavailable, the notification step makes bounded retries. Check the broker logs for the reported GitHub retry and reset headers. Rerun the failed publish job once GitHub is available. An optional GitHub token with read access increases the API rate limit.

## Auto-update without a broker

Install the first signed release manually. Release binaries check the most recent 100 GitHub releases once when Cove starts and consider the newest release on the selected channel. A standalone installation automatically downloads, verifies, installs, and restarts for a newer release. Set `COVE_AUTO_UPDATE=0` to require confirmation. Under systemd, automatic installation defaults to off. This path uses no broker, extra credentials, or background polling.

## Optional broker for immediate notifications

Run a release binary as `cove release-broker` on a Linux host reachable by Actions and your installations. Use a service account with a persistent writable directory for its state file. Terminate TLS in a reverse proxy on the same host. The broker listens on loopback and uses the repository and public key embedded in its binary. Example Caddy configuration:

```caddyfile
updates.example.com {
    reverse_proxy 127.0.0.1:8090
}
```

Set these environment variables on the broker service:

- `COVE_BROKER_ADDR` defaults to `127.0.0.1:8090`. Use a loopback IP and port.
- `COVE_BROKER_STATE` is the path to the persistent state file. Its parent directory must exist. Use one broker writer for that file.
- `COVE_WEBHOOK_SECRET` is the same write credential supplied to CI.
- `COVE_BROKER_TOKEN` is a separate read credential of at least 32 characters.
- `COVE_GITHUB_TOKEN` optionally authenticates the broker's read-only GitHub API calls.

For a private Tailscale broker, serve the loopback broker with `sudo tailscale serve --bg --https=8443 http://127.0.0.1:8090`. Configure a GitHub OIDC federated identity with the `auth_keys` scope and `tag:cove-release`. Use the subject issued by the release workflow's `production` environment. Grant the tag access to the broker's tailnet address on TCP 8443, and set the repository variables `TS_OAUTH_CLIENT_ID`, `TS_AUDIENCE`, and `COVE_BROKER_URL`. [Tailscale workload identity federation](https://tailscale.com/docs/features/workload-identity-federation) · [GitHub OIDC subject formats](https://docs.github.com/en/actions/reference/security/oidc#immutable-subject-claims)

On each installation, set `COVE_BROKER_URL` and `COVE_BROKER_TOKEN`. The same broker read token can provision multiple installations and should stay in the Go process environment. `COVE_UPDATE_CHANNEL` can explicitly select `stable` or `prerelease`. It defaults to the channel of the installed release. Channels synchronize independently. Standalone nodes install and restart automatically by default. Set `COVE_AUTO_UPDATE=0` to require confirmation. Normal SemVer precedence applies when switching channels. A development build has updates disabled without release trust configuration.

Nodes connect outbound to `GET /events` over WSS with the read bearer token. The broker first sends `{"type":"update.sync"}`, then sends `update.available` with `version`, `channel`, and `release_id` on publications. Nodes fetch authenticated `GET /latest/{channel}` over HTTPS on startup, on reconnect, and when nudged by an event. That endpoint returns an ETag and signed manifest, or HTTP 204 for an empty channel. The WebSocket carries hints only. Reconnection uses exponential backoff with jitter. GitHub is contacted only for webhook validation and actual artifact downloads.

## Browser protocol and installation

Use Cove locally on loopback, or over HTTPS via Tailscale Serve or a local proxy that overwrites `X-Forwarded-Proto` based on actual TLS. The existing UI key authenticates `GET /api/version`, `GET /api/update`, and the browser `/ws`. The version response provides `version`, `channel`, `commit`, and `build_timestamp`. The update API returns the installed and available versions, selected channel, phase, byte counts, and any error.

Browser `update.available` events announce the version and channel. `update.status` events carry the current update API snapshot. The SPA fetches a fresh snapshot as soon as the browser WebSocket connects, including after a disconnect. The SPA calls `POST /api/update/download` to stage the update and `POST /api/update/install` after the user confirms the shutdown. Both actions require the `X-Cove-Key` header. Downloading and verification run concurrently with chat.

Cove checks the platform and OS version, verifies the signed manifest, then checks the streamed byte count and SHA-256. It stages downloads in the executable's directory for same-filesystem replacement and discards interrupted or failed downloads. Installation requires a user-managed executable and a writable installation directory. On Unix the process must own the executable with its effective user and group. Keep the installation directory writable only by trusted operators.

On confirmation, Cove shuts down its HTTP, WebSocket, and peer connections. A separate helper waits for process exit, checks the staged file again, keeps a backup, then replaces the executable. Windows waits on the parent process handle and retries replacement on sharing conflicts. Unix keeps the executable's permission bits. The macOS distribution is a standalone signed executable. In automatic mode, the helper starts Cove again with its original environment and working directory. In manual mode, restart Cove with its original environment, working directory, and `COVE_DATA` after the helper finishes. Reconnected tabs will offer to reload the updated SPA.

For package-managed or read-only installs, deploy the new release through the package or service owner. For a supervised install, the helper must survive the parent shutdown. The sample systemd service uses the default control-group stop behavior. Stop that unit and run Cove manually with its original data and working directory before using in-app installation, or replace the stopped service's binary through your normal deployment procedure.

## Recovery and rollback

If a replacement fails, the helper keeps or restores the previous executable. It records the install status in `COVE_DATA/update-result.json`. The next launch surfaces failed installs, and the helper logs provide further detail. The helper preserves configuration, SQLite data, and attachments.

Following a successful update the previous executable is retained beside the installed one as `.<executable-name>.cove-previous`. If the new binary starts but behaves incorrectly, stop all Cove processes and run the installed binary with `rollback` (for example, `./cove rollback` or `cove.exe rollback`). Wait for the helper to finish, then start Cove with `COVE_AUTO_UPDATE=0` so it stays on the rolled-back version. Rollback swaps the installed and saved executables, and the broker can offer the newer version again. The command rolls back the binary and embedded SPA. Database migrations require the release's separate compatibility or data-recovery procedure.

If the new executable cannot launch, stop Cove, move the failed binary aside, and restore `.<executable-name>.cove-previous` to the original executable path. An interrupted transaction may instead leave `.<executable-name>.cove-recovery`, which holds the executable copied immediately before replacement. Verify that no helper still runs, restore that file if present, and clear a leftover `.<executable-name>.cove-install-lock` directory and its job file. Leave the data directory in place. If the broker is offline, installations continue to run and recover the latest accepted release after reconnecting.
