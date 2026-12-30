# Receive Flow

When the computer that publishes an app also builds it, it sends the version over SSH and `selfupdate receive <owner/repo>` (`selfupdate.Receive`) reads it from its standard input. Every branch is verified in `tests/sent_test.go`.

```mermaid
flowchart TD
    A["Receive(ReceiveConfig)"] --> K["Read the publishers of the app"]
    K --> I{"App installed?"}
    I -->|no| EI["ErrNotInstalledYet"]
    I -->|yes| S{"manifest.txt signed<br/>by one of them?"}
    S -->|no| ES["ErrPublisher"]
    S -->|yes| N{"This app, newer than<br/>the running version?"}
    N -->|no| EN["ErrSentVersion / ErrNotNewer /<br/>ErrFailedBefore"]
    N -->|yes| C{"Same compose.yaml<br/>as the installed one?"}
    C -->|no| EC["ErrServicesChanged"]
    C -->|yes| D{"Image whole, with its<br/>own name only?"}
    D -->|no| ED["ErrSentVersion"]
    D -->|yes| U["APPLY_FLOW.md<br/>docker load instead of docker pull"]
```

## Step-by-Step Walkthrough

1. **Who may send:** the public keys come from `/etc/selfupdate/publishers/`, one per line. No file means nobody.
2. **Signature first:** the package is a tar with `manifest.txt`, `manifest.sig` and `image.tar.gz`, in that order. The manifest is read into memory and checked before anything else is read.
3. **What it is:** the image name must be the one of `<owner/repo>`, and the version newer than the running one. A version this server already took back is refused.
4. **Same services:** the manifest carries the digest of `compose.yaml`; it must be the installed one. A version that changes the services comes from GitHub.
5. **The image:** it is written to a temporary file in `/opt/<app>` while its digest is computed; a wrong digest, or any other image name inside, deletes it.
6. **Apply:** the same steps as an update from GitHub ([APPLY_FLOW.md](APPLY_FLOW.md)): copy of the database, `docker load`, migration, switch, `/health`, and back if it does not answer.
