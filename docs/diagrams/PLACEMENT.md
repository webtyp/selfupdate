# Ecosystem Placement (`webtyp/selfupdate`)

## Context

`webtyp/selfupdate` is native-only tooling for Linux server provisioning and supervision. Its root module (`webtyp.com/selfupdate`) depends only on `webtyp.com/deploy`, `webtyp.com/lang`, `webtyp.com/update` (including `webtyp.com/update/keyless`), and the Go standard library—with zero external third-party dependencies. Test-only dependencies (`webtyp.com/gorelease`, `webtyp.com/ghaction`, `webtyp.com/crypto`) are isolated in `tests/go.mod`.

## Diagram

```mermaid
flowchart TD
    Deploy["webtyp.com/deploy<br/>(target contract)"] --> SelfUpdate["webtyp.com/selfupdate<br/>(root module, 0 external deps)"]
    Lang["webtyp.com/lang<br/>(messages)"] --> SelfUpdate
    Update["webtyp.com/update &amp; update/keyless<br/>(manifest, checksum, Sigstore v0.3)"] --> SelfUpdate
    Stdlib["Go Standard Library<br/>(net/http, crypto/*, os)"] --> SelfUpdate

    SelfUpdate --> App["webtyp/app"]
    SelfUpdate --> GoRelease["webtyp/gorelease"]

    SelfUpdate --> TestsMod["webtyp.com/selfupdate/tests<br/>(tests/go.mod)"]
    GoRelease --> TestsMod
    GHAction["webtyp.com/ghaction"] --> TestsMod
    Crypto["webtyp.com/crypto"] --> TestsMod
```

## Walkthrough

1. **Root module dependencies (`go.mod`):** `webtyp.com/selfupdate` imports only `webtyp.com/deploy`, `webtyp.com/lang`, `webtyp.com/update` (`update` + `update/keyless`), and the Go standard library, keeping the shipped binary and consumers free of external third-party modules.
2. **Consumers:** `webtyp/app` and `webtyp/gorelease` import `webtyp.com/selfupdate` for target declarations, `compose.yaml` generation, and supervisor orchestration.
3. **Isolated test module (`tests/go.mod`):** `webtyp.com/selfupdate/tests` imports `webtyp.com/gorelease`, `webtyp.com/ghaction`, and `webtyp.com/crypto` to verify release-workflow synchronization without pulling build/UI or external dependencies into the root `go.mod`.
