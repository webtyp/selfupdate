# selfupdate
<img src="docs/img/badges.svg">

## Why This Exists

`selfupdate` is the Go library and CLI that installs and updates a self-hosted [WebTyp](https://github.com/webtyp) application on a Linux server running [Docker Compose](https://docs.docker.com/compose/). You interact with it in two moments: once when provisioning a server (`selfupdate install`), and continuously inside the [supervisor container](docs/ARCHITECTURE.md#1-overview-in-one-minute) (`selfupdate serve`), which is the **only** container in the stack allowed to talk to the Docker daemon (`/var/run/docker.sock`).

- **Without `selfupdate`:** Updating an application on an office or clinic server requires someone to SSH in and run `docker compose pull && docker compose up -d` (or use an unverified poller like Watchtower). If a user is saving a form at that moment, their session is cut off; if the `:latest` tag was overwritten with a broken build or a failing migration, the server stays down until an administrator manually restores a backup.
- **With `selfupdate`:**
  1. **Signed releases and immutable digests:** Every release is built and signed keyless by the app repository's own GitHub Actions workflow (`.github/workflows/release.yml` from [`gorelease.AppReleaseWorkflow`](https://github.com/webtyp/gorelease), D41): its [Sigstore](https://www.sigstore.dev/) bundle signs `checksums.txt`, which lists `manifest.txt` and `compose.yaml`. `selfupdate` accepts only a bundle issued to that repository's release workflow for that tag ([check flow](docs/diagrams/CHECK_FLOW.md)); no publisher key exists to steal. It pulls the image by its immutable [`@sha256` digest](https://docs.docker.com/dhi/core-concepts/digests/)—never by a mutable tag. A server installed before D41 still accepts a release signed with its `/opt/<app>/update.pub` for one version; a keyless install removes that file.
  2. **The app chooses *when*; the supervisor executes *how*:** The web app knows when users have active sessions, so it calls the supervisor over an internal bearer-authenticated [HTTP API](docs/ARCHITECTURE.md#34-supervisor-phases--http-protocol-diagram) only when safe.
  3. **Automatic backup, migration, and rollback:** Before switching, `selfupdate` dumps PostgreSQL to `/opt/<app>/backups/`, runs migrations with the [database owner role](docs/ARCHITECTURE.md#42-least-privilege-database-separation-db_owner-vs-db_app), switches the `app` container, and probes `HTTPS /health` ([apply flow](docs/diagrams/APPLY_FLOW.md)). If the new version fails to become healthy within 120 seconds, `selfupdate` automatically restores the previous `compose.yaml` and image.

---

## Before You Start

1. **On the publisher's machine:**
   - Declare `Target: selfupdate.Server` ([target.go](target.go)) in your app's `config/deploy.go` ([`webtyp/deploy`](https://github.com/webtyp/deploy)).
   - Setup the target using `selfupdate.NewTarget(selfupdate.TargetConfig{RootDir: "."})` to validate the environment and deployment configuration.
   - Declare `CI: gorelease.Actions` and publish at least one Release: `gopush` pushes the tag and the app's release workflow builds and signs it (no key on your machine).
2. **On the target Linux server:**
   - Root access (`sudo`). On Debian, `install` puts [Docker Compose v2](https://docs.docker.com/compose/) itself when it is missing.
   - The keys below. DEPLOY hands over the GitHub and DNS ones; `install` asks for all of them when a person runs it at a terminal:
     - `GITHUB_TOKEN`: classic [GitHub personal access token](https://docs.github.com/en/authentication/keeping-your-account-and-data-secure/managing-your-personal-access-tokens) with `repo` and `read:packages` (GitHub's image registry accepts no fine-grained one).
     - `TUNNEL_TOKEN` (optional; empty = the app is reached from the local network only; an app on the internet needs the three keys typed at the terminal the first time): [Cloudflare Tunnel](https://developers.cloudflare.com/cloudflare-one/connections/connect-networks/) connector token routing your domain to `https://app:8444`.
     - `DNS_TOKEN`: [Cloudflare API token](https://developers.cloudflare.com/fundamentals/api/get-started/create-token/) (`Zone.DNS:Edit`) for TLS certificate renewal.

---

## Step-by-Step Guide

### Step 1: Prepare the server from DEPLOY (once)

**Goal:** let your machine install this app on the server, and nothing else, without a script or a command typed there.

Open the project with `webtyp dev` and go to the **DEPLOY** tab. It shows one step at a time ([target_prepare.go](target_prepare.go), D47):

1. **Server SSH address**: `user@server`, such as `deploy@203.0.113.7`. The user can be new. Saved as `SERVER_SSH` in the project's `.env`.
2. **Administrator's user on the server**: the one that can use `sudo`. Saved as `SERVER_ADMIN`. Your SSH key must already enter with it; if it does not, the step shows the `ssh-copy-id` command.
3. **Administrator's password**: it goes through the SSH connection to `sudo` and is not saved, logged or put in an argument.

With that password DEPLOY runs [scripts/install.sh](scripts/install.sh) (generated by `InstallScriptSh`): it downloads the latest release of `webtyp/selfupdate`, verifies `checksums.txt` keyless with a pinned `cosign`, installs `/usr/local/bin/selfupdate` owned by root and runs `selfupdate allow-install <user> <owner/repo>` (`AllowInstall`, [installrule.go](installrule.go)). That creates the user without password or administrator groups, gives it the SSH keys that already enter as the administrator and writes its sudo rule. It touches no firewall, SSH server, Docker or virtual machine, and repeating it is safe.

If the server is reached through [Tailscale SSH](https://tailscale.com/docs/features/tailscale-ssh) and your network asks a person to approve the connection, the step shows the link: open it, approve and press Enter. Tailscale answers «tailnet policy does not permit you to SSH as user» both for a user its rules leave out and for one that does not exist on the server yet. DEPLOY tells them apart by asking the server as the administrator: a missing user is created with the password step; only for one that exists does it show the exact rule to add.

Expected result: the step turns into `✅` and the next one is the GitHub token, or `✅ Ready to deploy`.

### Step 2: Install the application (`selfupdate install`)

Say what you changed in the DEPLOY tab, or run `gopush`. In the **Local network** and **Tailscale** modes your computer builds the version and sends it straight to the server ([receive flow](docs/diagrams/RECEIVE_FLOW.md)); in the GitHub mode the server downloads it, as described here. When GitHub has published the version, it runs `selfupdate install <owner/repo>` on the server ([install flow](docs/diagrams/INSTALL_FLOW.md)).

`selfupdate install` ([install.go](install.go)) verifies the latest Release, creates `/opt/shop` ([on-disk layout](docs/ARCHITECTURE.md#22-server-directory-layout-optapp)), writes `/opt/shop/secrets/*` with container UID ownership ([secret contract](docs/ARCHITECTURE.md#43-secret-file-ownership-contract)) and `/opt/shop/docker/config.json` for authenticated `ghcr.io` pulls, waits for `db` healthy, runs migrations, starts all 5 services (`db`, `migrate`, `app`, `cloudflared`, `selfupdate`), waits for `https://<LAN_ADDRESS>:443/health`, logs each stage to `stderr` (with the last 30 log lines of the failing service on error), and prints the installed version to `stdout`. Re-running it with a newer release does what the supervisor does ([apply flow](docs/diagrams/APPLY_FLOW.md)): it copies the database first and goes back to the running version when the new one does not answer; `secrets/*` and `LAN_ADDRESS` are kept:

```text
v1.0.0
```

**Nobody types `sudo` again (D39).** The rule ([installrule.go](installrule.go), checked with `visudo -cf`) lets that user repeat **exactly** `/usr/local/bin/selfupdate install <owner/repo>` without a password, and nothing else (no other repo, subcommand or program). DEPLOY and `gopush` ([target_install.go](target_install.go)) wait until GitHub published the version and run that command with your own SSH key. They read the SSH destination from `SERVER_SSH` in the project's `.env` and, if present, `LAN_ADDRESS`, the server's address the app is published on (without it a new server answers only to itself, `127.0.0.1`). Both are configuration, not secrets.

**The keys travel through the SSH command's standard input** ([install_input.go](install_input.go)), never as arguments, files or logs, and only when the server says it lacks one. The GitHub token is typed once in DEPLOY (GitHub has no way to create it from a program); the Cloudflare DNS token is created by the framework ([`goflare.DNSToken`](https://github.com/webtyp/goflare/blob/main/docs/ARCHITECTURE.md)).

**`selfupdate` updates itself (D40).** Before installing an app, `install` checks its own latest signed release (`webtyp/selfupdate`), verifies it (`update.InstallRelease`: Sigstore signature of the release workflow, then `checksums.txt`), replaces `/usr/local/bin/selfupdate` and runs again with the same arguments ([selfupgrade.go](selfupgrade.go)); it never installs a lower version, and refuses when the binary or its folder can be written by anyone but root (`ErrBinaryWritable`). The root operations live in code (`RootCommands`), so a new one reaches the server's sudoers file with the next update. Nobody installs the binary by hand.


### Step 3: Check and apply updates over the Supervisor HTTP API

Inside the Compose network, `selfupdate serve <owner/repo> <app>` ([serve.go](serve.go), [supervisor.go](supervisor.go)) listens on `http://selfupdate:8080` authenticated by `/opt/<app>/secrets/supervisor_token` ([phases diagram](docs/diagrams/PHASES.md)):

```bash
TOKEN=$(sudo cat /opt/shop/secrets/supervisor_token)

# 1. Inspect current state (GET /status -> 200 OK)
sudo docker compose -f /opt/shop/compose.yaml exec selfupdate \
  wget -qO- --header="Authorization: Bearer $TOKEN" http://127.0.0.1:8080/status
# -> {"version":"v1.0.0","phase":"idle"}

# 2. Check GitHub for a newer signed release (POST /check -> 200 OK)
sudo docker compose -f /opt/shop/compose.yaml exec selfupdate \
  wget -qO- --post-data="" --header="Authorization: Bearer $TOKEN" http://127.0.0.1:8080/check
# -> {"version":"v1.0.0","available":"v1.1.0","phase":"available"}

# 3. Apply the waiting release in the background (POST /apply -> 202 Accepted)
sudo docker compose -f /opt/shop/compose.yaml exec selfupdate \
  wget -qO- --post-data="" --header="Authorization: Bearer $TOKEN" http://127.0.0.1:8080/apply
# -> {"version":"v1.0.0","available":"v1.1.0","phase":"applying"}

# 4. Restore a plain .sql dump from /opt/shop/backups/
sudo docker compose -f /opt/shop/compose.yaml exec selfupdate \
  selfupdate restore shop backup.sql
```

`POST /restore` does not take `supervisor_token`: the app container holds that one, and a flaw in the app must not put an old backup back. It takes `/opt/<app>/secrets/restore_token` (root only, never mounted into a container), which `selfupdate restore` reads. A server installed before it has none: the next `install` writes it, and until then `/restore` stays closed.

### Step 3b: Mount the App-Side "Updates" Screen (`selfupdate/updates`)

```go
// config/backend/backend.go
{Name: updates.Definition.Name, Build: func(d backend.Deps) (model.ModuleNaming, error) {
	return updates.New(d.DB, d.IDs, backend.NewSupervisorClient(backend.SupervisorURL, env.Get("SUPERVISOR_TOKEN")), d.SignedInBrowserCount, d.TenantID)
}},
```

Its tables (who pressed «Check now» or «Apply update», and when) come from [updates/migrate](updates/migrate/migrate.go): `appkitc` adds that step to `config/backend/migrations.go` once `updates.Definition` is in `App.Modules`.

### Step 4: Generate `compose.yaml` from Go

To generate or inspect the canonical `compose.yaml` ([composefile.go](composefile.go)) in Go tooling:

```go
package main

import (
	"webtyp.com/fmt"
	"webtyp.com/selfupdate"
)

func main() {
	composeBytes, err := selfupdate.ComposeFile(selfupdate.App{
		Name:   "shop",
		Domain: "app.example.com",
		Repo:   "acme/shop",
	})
	if err != nil {
		fmt.Println(err)
		return
	}
	name, domain, err := selfupdate.ParseComposeApp(composeBytes)
	if err != nil {
		fmt.Println(err)
		return
	}
	fmt.Printf("app=%s domain=%s dir=%s\n", name, domain, selfupdate.AppDir(name))
}
```

Expected output:

```text
app=shop domain=app.example.com dir=/opt/shop
```

For all exported path/env constants and sentinel errors, see [layout.go](layout.go), [composefile.go](composefile.go), [install.go](install.go), [check.go](check.go), [apply.go](apply.go), and [supervisor.go](supervisor.go).

---

## Documentation Map

| Order | Document | What question it answers & when to read it |
|---|---|---|
| 1 | [docs/ARCHITECTURE.md](docs/ARCHITECTURE.md) | **How does the system work inside?** On-disk layout in `/opt/<app>`, the 5 Compose services, secret UID ownership, and security boundaries. |
| 2 | [docs/diagrams/COMPOSE_FILE.md](docs/diagrams/COMPOSE_FILE.md) | **How is `compose.yaml` validated and generated?** Input rules in `ComposeFile(App)` called by `gorelease`. |
| 3 | [docs/diagrams/INSTALL_FLOW.md](docs/diagrams/INSTALL_FLOW.md) | **What happens during `selfupdate install`?** First-time provisioning from credential check to initial health probe. |
| 4 | [docs/diagrams/SERVE_FLOW.md](docs/diagrams/SERVE_FLOW.md) | **How does the `selfupdate` container start?** Secret loading, 24h backup loop, and HTTP listener startup. |
| 5 | [docs/diagrams/PHASES.md](docs/diagrams/PHASES.md) | **How do HTTP calls move the supervisor state?** Transitions between `idle`, `checking`, `available`, `applying`, `rolled_back`, and `backing_up`. |
| 6 | [docs/diagrams/CHECK_FLOW.md](docs/diagrams/CHECK_FLOW.md) | **How is a GitHub Release verified?** Tag comparison, failed blocklist, P-256 signature verification, and `compose.yaml` digest check. |
| 7 | [docs/diagrams/APPLY_FLOW.md](docs/diagrams/APPLY_FLOW.md) | **How does an update switch containers and roll back?** Database backup, digest pull, migration, health polling, and automatic rollback. |
| 8 | [docs/diagrams/RECEIVE_FLOW.md](docs/diagrams/RECEIVE_FLOW.md) | **How does the server take a version built on a person's computer?** Publisher list, signature, same services, image checks. |
| 9 | [docs/diagrams/PLACEMENT.md](docs/diagrams/PLACEMENT.md) | **Where does `selfupdate` sit in the ecosystem?** Root module dependencies, isolated `tests/go.mod`, and consumers (`app`, `gorelease`). |
