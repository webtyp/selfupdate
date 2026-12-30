# selfupdate — Architecture

## 1. Overview in One Minute

`selfupdate` is the **supervisor** of a self-hosted [WebTyp](https://github.com/webtyp) application: a companion container that runs next to the application inside [Docker Compose](https://docs.docker.com/compose/) and is the **only** container allowed to talk to the Docker daemon (`/var/run/docker.sock`).

You encounter `selfupdate` in two places:
1. **When provisioning a server for the first time (`selfupdate install <owner/repo>`):** One command verifies the latest signed GitHub Release, generates isolated database credentials, creates `/opt/<app>`, runs database migrations, and starts the stack.
2. **While the application is running (`selfupdate serve <owner/repo> <app>`):** The supervisor container checks whether a newer signed version was published on GitHub, pulls the new container image by its `@sha256` digest, runs database migrations, switches the `app` container, and automatically rolls back to the previous image if the new one does not answer `HTTPS /health` in time.

**Who decides what:**
- **The application decides *when* to update:** Because the web application tracks active user sessions, it knows when no one is in the middle of their work (or waits for the maintenance window). It drives the supervisor over an internal HTTP API (`GET /status`, `POST /check`, `POST /apply`).
- **The supervisor decides *how* to update:** It accepts only releases its app repository's release workflow signed keyless (D41), talks to GitHub, writes `/opt/<app>/backups/`, runs migrations as the database owner, and recreates the `app` service. The application itself never touches `/var/run/docker.sock`—because access to the Docker socket is equivalent to `root` on the host machine.

For the ecosystem-wide design rationale behind self-hosted deployments, see [SELFHOST_DOCKER_DESIGN.md](https://github.com/webtyp/docs/blob/main/SELFHOST_DOCKER_DESIGN.md).

---

## 2. Repository Pieces & On-Disk Layout

### 2.1 Files in This Repository

| File | Single Responsibility | Related Diagram |
|---|---|---|
| `target.go`, `target_install.go` | `selfupdate.Server` (`deploy.TargetID`) used in an app's `config/deploy.go`: `Check` asks the server over SSH what it lacks, `InstallVersion` installs a published version there. | — |
| `sent.go` | `SentVersion.Pack` (the computer that publishes) and `Receive` (the server): a version signed by a publisher and sent over SSH. | [diagrams/RECEIVE_FLOW.md](diagrams/RECEIVE_FLOW.md) |
| `target_prepare.go` | D47: prepares a server that lacks the user, the program or the permission. It asks for the administrator's user and password, sends the password to `sudo` through the SSH command's standard input and runs `allow-install` there. A connection that Tailscale holds for approval is reported at once with its link. When Tailscale refuses the user, the administrator's connection says whether that user exists: missing, it is created; existing, the step is the rule to add. | — |
| `install_input.go` | `InstallInput`: the keys DEPLOY hands to `install` through its standard input. | — |
| `lock_unix.go` | The lock on `/opt/<app>/apply.lock` that keeps `install`, the supervisor and a restore from switching the app at once. | — |
| `layout.go` | Defines the canonical directory paths (`/opt/<app>`), file names, service names, ports, UIDs, and environment keys shared with [`webtyp/deploy`](https://github.com/webtyp/deploy) and [`webtyp/gorelease`](https://github.com/webtyp/gorelease). | — |
| `composefile.go` | Validates `App{Name, Domain, Repo}` and renders the canonical `compose.yaml` template. | [diagrams/COMPOSE_FILE.md](diagrams/COMPOSE_FILE.md) |
| `github.go` | Implements the `Releases` interface over the GitHub REST API (`Latest()` and `Download()`). | [diagrams/CHECK_FLOW.md](diagrams/CHECK_FLOW.md) |
| `check.go` | Implements `Checker.Check(State)`: verifies that a release is newer, not marked failed, signed keyless by the app repository's release workflow for its tag (or, during the D41 migration, with `update.pub`), and matches the `compose.yaml` digest. | [diagrams/CHECK_FLOW.md](diagrams/CHECK_FLOW.md) |
| `compose.go` | Implements the `Engine` interface (`Backup`, `Pull`, `Migrate`, `Switch`, `Healthy`) over the `docker` and `docker compose` CLI and an internal HTTPS `/health` probe. | [diagrams/APPLY_FLOW.md](diagrams/APPLY_FLOW.md) |
| `apply.go` | Implements `Applier.Apply(State, Update)`: orchestrates backup, pull, compose replacement, migration, container switch, health polling, backup pruning, and automatic rollback. | [diagrams/APPLY_FLOW.md](diagrams/APPLY_FLOW.md) |
| `state.go` | Atomic JSON persistence (`LoadState`, `State.Save`, `State.HasFailed`) for `/opt/<app>/state.json`. | — |
| `supervisor.go` | Thread-safe state machine (`Supervisor`) and bearer-authenticated HTTP handler (`GET /status`, `POST /check`, `POST /apply`, and `Backup`). | [diagrams/PHASES.md](diagrams/PHASES.md) |
| `install.go` | Implements `Install(InstallConfig)`, `DecodePublicKey`, `ParseComposeApp`, and `InitDBSQL` for first-time server provisioning. | [diagrams/INSTALL_FLOW.md](diagrams/INSTALL_FLOW.md) |
| `serve.go` | Implements `OpenSupervisor` and `RunBackupLoop` for the long-running supervisor container. | [diagrams/SERVE_FLOW.md](diagrams/SERVE_FLOW.md) |
| `cmd/selfupdate/main.go` | CLI entry point dispatching `selfupdate install <owner/repo>` and `selfupdate serve <owner/repo> <app>`. | [diagrams/INSTALL_FLOW.md](diagrams/INSTALL_FLOW.md), [diagrams/SERVE_FLOW.md](diagrams/SERVE_FLOW.md) |
| `tests/go.mod` | Separate test module (`webtyp.com/selfupdate/tests`) isolating release-workflow sync dependencies (`gorelease`, `ghaction`) so the root module stays free of external and build/UI dependencies. | [diagrams/PLACEMENT.md](diagrams/PLACEMENT.md) |

### 2.2 Server Directory Layout (`/opt/<app>/`)

Everything belonging to one application lives under `/opt/<app>/` (where `<app>` is `App.Name`), with directory mode `0700` owned by `root`:

| Path in `/opt/<app>/` | What it holds | Written by |
|---|---|---|
| `compose.yaml` | The 5 Docker Compose services; `app` and `migrate` reference `image: ${APP_IMAGE}`. | Generated by `ComposeFile` during `gorelease`, verified and written at `install` and on every `Apply`. |
| `.env` | `APP_IMAGE=<image>@sha256:<digest>`, `APP_DOMAIN`, `SUPERVISOR_IMAGE=ghcr.io/webtyp/selfupdate@sha256:<digest>` (from the latest signed release of `webtyp/selfupdate`: `ResolveSupervisorImage`, never a moving tag), `LAN_ADDRESS` (contains zero secrets). | Created by `install`; `APP_IMAGE` is updated atomically by the supervisor on every switch. |
| `update.pub` | D41 migration only: raw DER bytes of the laptop key that signed releases before keyless. | Kept by `install` when an earlier install left it; removed by a keyless install. |
| `secrets/` | One file per secret (mode `0400`), owned by the exact container UID that reads it. | Created by `install`; random passwords (`db_owner_password`, `db_app_password`, `supervisor_token`) are preserved across re-runs. |
| `docker/config.json` | Docker registry credentials (`ghcr.io`, mode `0600`, root) derived from `secrets/github_token`; passed via `DOCKER_CONFIG` by `install` and mounted `:ro` in `selfupdate`. | Created by `install`. |
| `state.json` | JSON record of `version`, `image`, `previous_version`, `previous_image`, and `failed` versions (mode `0600`). | Written atomically by `install` and `Applier.Apply`. |
| `backups/` | Timestamped PostgreSQL SQL dumps (`YYYYMMDD-HHMMSS_<version>.sql`); the newest 7 dumps are kept. | Written by `Applier.Apply` before every switch and by `Supervisor.Backup` every 24 hours. |

### 2.3 Docker Compose Services

The canonical `compose.yaml` (see golden output in [tests/testdata/compose.golden.yaml](../tests/testdata/compose.golden.yaml)) defines 5 services:

| Service | Container Image | Network & Ports | Purpose |
|---|---|---|---|
| `db` | `postgres:17` (`DBImage`) | Internal network only (no host port); health check via `pg_isready` | Stores application data in the `db_data` volume; runs `secrets/initdb.sql` on first boot to create `<db>_app`. |
| `migrate` | `${APP_IMAGE}` (profile `migrate`) | Internal network; waits for `db` healthy | One-off service (`entrypoint: ["/app/migrate"]`) invoked only by the supervisor using `database_owner_url`. |
| `app` | `${APP_IMAGE}` | Publishes `${LAN_ADDRESS}:443:8443` (office door); exposes `8444` internally (internet door) | Runs `/app/server` with the rows-only `database_url` secret, `FILES_LOCATION=/app/files` (`files` volume), and stores TLS certificates in the `certs` volume. |
| `cloudflared` | `cloudflare/cloudflared:2026.9.3` (`TunnelImage`) | Internal network; reaches `https://app:8444` | Only with a tunnel token (compose profile `tunnel`). Connects outbound to Cloudflare using `tunnel_token` with `--no-autoupdate`. |
| `selfupdate` | `${SUPERVISOR_IMAGE}` | Internal network (`http://selfupdate:8080`); mounts `/var/run/docker.sock`, `/opt/<app>:/opt/<app>`, and `/opt/<app>/docker:/opt/<app>/docker:ro` (`DOCKER_CONFIG`) | Runs `selfupdate serve <owner/repo> <app>`. Mounting `/opt/<app>` at the identical path inside the container ensures relative secret and volume paths in `compose.yaml` resolve identically on the host daemon. |

---

## 3. Step-by-Step Flows

### 3.1 Generating the Compose File — [diagram](diagrams/COMPOSE_FILE.md)

During release publication, [`webtyp/gorelease`](https://github.com/webtyp/gorelease) calls `selfupdate.ComposeFile(App{Name, Domain, Repo})` using the values declared in the application's `config/deploy.go`. `ComposeFile` validates that:
1. `Name` starts with a lowercase ASCII letter and contains only lowercase letters, digits, and dashes (`ErrAppName` otherwise).
2. `Domain` has at least two dot-separated labels of lowercase letters, digits, and interior dashes (`ErrAppDomain` otherwise).
3. `Repo` has the form `<owner>/<repo>` (`ErrAppRepo` otherwise).

Because PostgreSQL unquoted identifiers cannot contain dashes, `ComposeFile` derives the database name `<db>` by replacing `-` with `_` in `App.Name`. The resulting `compose.yaml` is uploaded as a Release asset and its SHA-256 digest is embedded inside the signed `manifest.txt`.

Developers must also declare `selfupdate.NewTarget(selfupdate.TargetConfig{RootDir: "."})` to validate that the required configuration (`web/server/main.go` and runtime secrets via `Store`) and deployment target are valid before allowing a build or deployment.

### 3.2 First-Time Server Installation — [diagram](diagrams/INSTALL_FLOW.md)

When an operator runs `selfupdate install <owner/repo>` (or calls `selfupdate.Install(cfg)`):
0. **Docker** (`InstallDocker`, `docker.go`, run by the `install` command): when Docker or its compose plugin is missing, installs Debian's packages without the recommended ones (they bring `needrestart`, which restarts other services). It touches no firewall, sshd nor users. Docker sets the `FORWARD` policy to `DROP`, which would also cut the virtual machines on a network bridge of the server, so a systemd drop-in (`docker.service.d/10-webtyp-bridges.conf`) leaves an `ACCEPT` for bridged traffic before every Docker start; if that rule cannot be set, Docker does not start.
1. **Input validation:** Validates `Repo` (`ErrAppRepo`), decodes `PublicKey` (`ErrPublicKey`), and checks that `GitHubToken` (`ErrNoGitHubToken`), and `DNSToken` (`ErrNoDNSToken`) are non-empty. An empty `TunnelToken` is an app that is not on the internet: `.env` gets no `COMPOSE_PROFILES=tunnel` and `cloudflared` is not started.
2. **Release verification:** Calls `Checker.Check(State{})` against GitHub. If no verified release exists, returns `ErrNoRelease`. Extracts `appName` and `domain` from the verified `compose.yaml` via `ParseComposeApp`.
3. **Directory & secret provisioning:** Creates `/opt/<app>`, `/opt/<app>/secrets`, `/opt/<app>/backups`, and `/opt/<app>/docker` (mode `0700`). Generates 32-byte random hex secrets for `db_owner_password`, `db_app_password`, and `supervisor_token` (or reuses existing files so re-running `install` never breaks an existing database volume). Writes all 9 files in `secrets/` with mode `0400` and their exact container UIDs (`0`, `999`, or `65532`), writes `docker/config.json` (mode `0600`, root) for `ghcr.io`, plus `compose.yaml` and `.env` (and `update.pub` only during the D41 migration).
4. **Stack bring-up & health check:** Runs `Engine.Pull(ref)` with `DOCKER_CONFIG=/opt/<app>/docker`, starts PostgreSQL (`docker compose up -d db`), waits for `db` to report `healthy` (up to 60s), runs schema migrations (`Engine.Migrate(ref)`), starts all services (`docker compose up -d`), and polls `https://<LAN_ADDRESS>:443/health` (`Compose{FromHost: true}`) verifying `ServerName=APP_DOMAIN`. Prints one line per stage to `stderr` (and the last 30 lines of the failing service's logs on error). Once healthy, writes `/opt/<app>/state.json` and prints the installed version.

**Repeating `install`** (what DEPLOY and `gopush` do with each version) on an app that already runs (`state.json` names a version) never uses step 4: it refreshes the secrets and `.env`, starts `db` and runs `Applier.Apply` ([3.6](diagrams/APPLY_FLOW.md)), so the database is copied first and a version that does not answer is taken back. A version that already failed on this server is refused (`ErrFailedBefore`); the running one is not migrated again. `LAN_ADDRESS` is kept unless a new one is given.

### 3.3 Booting the Supervisor Daemon — [diagram](diagrams/SERVE_FLOW.md)

Inside the `selfupdate` container, `selfupdate serve <owner/repo> <app>` calls `OpenSupervisor("/opt/<app>", repo, nil, nil)`:
1. Validates `repo` (`ErrAppRepo`).
2. Reads and decodes `/opt/<app>/update.pub` when an earlier install left it (D41 migration; `ErrPublicKey` if it is not a valid key).
3. Reads `/opt/<app>/secrets/github_token` (`ErrNoGitHubToken`) and `/opt/<app>/secrets/supervisor_token` (`ErrNoSupervisorToken`).
4. Starts `RunBackupLoop` in a background goroutine (calling `Supervisor.Backup()` every `24h`) and serves `Supervisor.Handler(token)` on `:8080`.

### 3.4 Supervisor Phases & HTTP Protocol — [diagram](diagrams/PHASES.md)

Only the `app` container communicates with `http://selfupdate:8080`, authenticating every request with `Authorization: Bearer <supervisor_token>` (compared in constant time via `crypto/subtle.ConstantTimeCompare`).

| Endpoint | Behavior & Phase Transitions |
|---|---|
| `GET /status` | Reads `state.json` and returns `Status{Version, Available, Phase, Message}` (`200 OK`). |
| `POST /check` | Moves phase from `idle` (or `rolled_back`) to `checking`. If a newer verified release is found, stores it in memory and enters `available` (`200 OK`). If nothing is newer, returns to `idle` (`200 OK`). If verification or GitHub fails, records the error in `Message`, returns to `idle`, and responds `502 Bad Gateway`. If already busy, responds `409 Conflict`. |
| `POST /apply` | Requires phase `available` (`409 Conflict` otherwise). Transitions immediately to `applying`, launches `Supervisor.Apply()` in a background goroutine, and responds `202 Accepted`. When `Apply()` finishes, phase becomes `idle` (on success or pre-switch error) or `rolled_back` (when the new image failed its health check and the previous version was restored). |

### 3.5 Checking for a New Version — [diagram](diagrams/CHECK_FLOW.md)

`Checker.Check(state)` enforces five gates before accepting a release:
1. **Newer version check:** Fetches the latest GitHub Release via `Releases.Latest()`. If `state.Version` is already equal to or newer than `Release.Tag` (checked via `update.IsOutdated`), returns `ok = false, err = nil`.
2. **Failed-version blocklist:** If `state.HasFailed(Release.Tag)` is true, skips the version (`ok = false, err = nil`) so a broken release is never retried in a loop.
3. **Signature verification first:** Downloads `checksums.txt` and its Sigstore bundle and verifies with `keyless.Verify(sums, bundle, update.ReleaseOf(Repo), tag)` that the app repository's release workflow signed them for this tag; then `update.ManifestOfChecksums` accepts `manifest.txt` only if it is the file listed there, **before** trusting any field inside it. A release without the bundle is accepted only with `update.pub` (D41 migration: `update.VerifyManifest(text, manifest.sig, PublicKey)`), otherwise `ErrUnsigned`.
4. **Tag-to-manifest binding:** Confirms `Manifest.Version == Release.Tag` (`ErrVersionMismatch` otherwise), preventing an attacker from re-uploading an old signed manifest under a new release tag.
5. **Compose digest verification:** Downloads `compose.yaml` from the release and verifies its SHA-256 digest against the signed manifest via `Manifest.CheckCompose(compose)`.

### 3.6 Applying an Update & Automatic Rollback — [diagram](diagrams/APPLY_FLOW.md)

`Applier.Apply(state, update)` updates the stack without risking data loss or prolonged downtime:
1. **Pre-switch database backup:** Runs `pg_dump` inside the `db` container into `/opt/<app>/backups/<timestamp>_<running_version>.sql` and prunes old backups beyond the newest 7 (`Keep`). If the dump fails, `Apply` aborts immediately before touching any container.
2. **Pull by digest:** Pulls `image@sha256:<digest>` (`Engine.Pull`). If the pull fails, `Apply` aborts with the current app untouched.
3. **Stage new `compose.yaml` & run migration:** Saves the current `compose.yaml` as `compose.yaml.prev`, writes the new verified `compose.yaml`, and runs `docker compose run --rm --no-deps migrate` with `APP_IMAGE` set to the new image (`Engine.Migrate`).
   - *If migration fails:* Restores `compose.yaml` from `compose.yaml.prev`, appends the new version to `state.Failed`, saves `state.json`, and returns `ErrMigrate`. The running `app` container was never stopped.
4. **Switch `app` container & poll health:** Writes `APP_IMAGE=<new_ref>` to `/opt/<app>/.env`, runs `docker compose up -d --no-deps app`, and polls `Engine.Healthy()` every 3 seconds (`Every`) for up to 120 seconds (`Wait`).
   - *If healthy:* Updates `state.json` with the new `Version` and `Image` (moving the old ones to `PreviousVersion` and `PreviousImage`) and returns.
   - *If unhealthy:* Restores `compose.yaml` from `compose.yaml.prev`, writes `PreviousImage` back to `.env`, recreates the `app` service, records the broken version in `state.Failed`, saves `state.json`, and returns `ErrUnhealthy` (moving the supervisor phase to `rolled_back`).

### 3.7 Receiving a Version from a Publisher's Computer — [diagram](diagrams/RECEIVE_FLOW.md)

`selfupdate receive <owner/repo>` installs a version that a person's computer built and sends over SSH, so an update in the same local network never travels to the internet and back. The server takes it only when the computer's public key is in `/etc/selfupdate/publishers/`, and from there it follows the same path as any update: backup, migration, switch, `/health`, and back if it fails.

The same command answers which version runs when it is asked (`Target.RunningVersion`): the question travels in place of the version, needs no publisher key and changes nothing. The DEPLOY tab uses it to say what is published and what is not.

It changes the image of the app and nothing else: a version whose `compose.yaml` differs from the installed one, and the first install, only come from GitHub.

### 3.8 Daily Database Backups

Every 24 hours (`BackupInterval`), `RunBackupLoop` invokes `Supervisor.Backup()`. While the dump runs, the supervisor enters phase `backing_up` (any concurrent `Check` or `Apply` receives `ErrBusy` / `409 Conflict`). Once the dump and pruning complete, the supervisor returns to the exact phase it held before (`idle` or `available`).

### 3.9 Restore — [diagram](diagrams/RESTORE_FLOW.md)

`selfupdate restore <app> <file>` sends `POST /restore` (`{"file":"<file>"}`) with the supervisor token so the supervisor owns the database lock (`PhaseRestoring`). `Applier.Restore` validates that `<file>` is a plain `.sql` inside `/opt/<app>/backups/`, takes a pre-restore backup, stops `app`, drops and recreates the database, loads `<file>` and `AppUserGrantsSQL`, runs `Migrate` and `Switch` with `state.Image`, and polls `Healthy()`. If any step fails after dropping the database, it performs a single rescue pass with the pre-restore backup and returns `ErrRestoreFailed`.

### 3.10 App-side module — [diagram](diagrams/UPDATES.md)

The app imports `selfupdate/updates`, `selfupdate/updates/backend` (server), and `selfupdate/updates/ui` (never the root `selfupdate` package, so Docker stays out of the app binary). `updates.New` receives `d.DB`, `d.IDs`, `backend.NewSupervisorClient(backend.SupervisorURL, token)`, `d.SignedInBrowserCount`, and `d.TenantID`. Its `Definition` declares `Uses: []model.ModuleUse{model.ManagesEverything}` so only administrators see the «Updates» screen. Its periodic task (`*/5 * * * *`) checks for updates and applies automatically when `signedInBrowserCount() == 0`; when browsers are signed in, the administrator can still apply from the UI button.

---

## 4. Security Boundaries & Contracts

### 4.1 Why Only `selfupdate` Mounts `/var/run/docker.sock`

Mounting `/var/run/docker.sock` inside a container grants root-equivalent control over the host. In this architecture, the public-facing `app` container runs as unprivileged user `65532` (`NonRootUID`) with no Docker socket and no access to `/opt/<app>/secrets/github_token` or `database_owner_url`. Even if a vulnerability were found in the web application, the attacker can only call the three fixed endpoints of `http://selfupdate:8080`, which only install releases signed keyless by the app repository's release workflow.

### 4.2 Least-Privilege Database Separation (`<db>_owner` vs. `<db>_app`)

On PostgreSQL's first boot, `/docker-entrypoint-initdb.d/10-app-user.sql` (mounted from `secrets/initdb.sql`, generated by `InitDBSQL`) creates a restricted role `<db>_app` that only has `SELECT, INSERT, UPDATE, DELETE` on tables and `USAGE, SELECT` on sequences.
- Schema changes (`CREATE TABLE`, `ALTER TABLE`) are executed exclusively by the one-off `migrate` container using `secrets/database_owner_url` (`<db>_owner`).
- The long-running `app` container receives only `secrets/database_url` (`<db>_app`) and cannot drop tables or alter schemas.

### 4.3 Secret File Ownership Contract

Standalone Docker Compose mounts host secret files into `/run/secrets/<name>` preserving their host UID and mode. Therefore, `selfupdate install` writes every secret file with mode `0400` (read-only by owner) and `chown`s it to the exact UID of the container process that reads it:

| File in `/opt/<app>/secrets/` | Read by Container | Host & Container UID | Mode |
|---|---|---|---|
| `db_owner_password`, `db_app_password` | `db` entrypoint (starts as `root`) / `install` | `0` (`root`) | `0400` |
| `initdb.sql` | `db` init script (runs as `postgres`) | `999` (`PostgresUID`) | `0400` |
| `database_url`, `database_owner_url`, `dns_token`, `supervisor_token` | `app` and `migrate` | `65532` (`NonRootUID`) | `0400` |
| `tunnel_token` | `cloudflared` | `65532` (`NonRootUID`) | `0400` |
| `github_token` | `selfupdate` supervisor (runs as `root`, never mounted in other containers) | `0` (`root`) | `0400` |

### 4.4 Two Network Doors & TLS Verification

The `app` container listens on two ports inside the Compose network:
- **Office door (`8443`, published on host `${LAN_ADDRESS}:443`):** Used by local LAN devices and by `Compose.Healthy()`, which connects to `https://app:8443/health` and verifies that the server's TLS certificate is valid for `APP_DOMAIN` (`tls.Config{ServerName: domain}`).
- **Internet door (`8444`, never published on the host):** Reached exclusively by the `cloudflared` container over the internal Docker network.

### 4.5 Who May Send a Version

Two signers exist and they are not equal:

| Signer | How the server knows it | What it may change |
|---|---|---|
| The app repository's release workflow on GitHub | Sigstore certificate naming the repository, the workflow and the tag | everything `install` manages, `compose.yaml` included |
| A computer in `/etc/selfupdate/publishers/<rule file>` | P-256 public key, added once by the administrator (`allow-install <user> <owner/repo> <key>`) | only the image of that app, only to a newer version |

- The list is owned by root; the SSH user that sends versions cannot write it. An empty or missing list means nobody may send.
- `compose.yaml` decides what each container may touch on the server, so a stolen laptop cannot use it to reach the host: `ErrServicesChanged`.
- The image must carry exactly one name, `ghcr.io/<owner>/<repo>:<version>`, in both lists Docker may read; otherwise a package could replace the image of the database (`ErrSentVersion`).
- Nothing is written to disk before the signature is checked, and Docker gets the image only after its digest matches.
- To withdraw a computer, delete its line from the file.
