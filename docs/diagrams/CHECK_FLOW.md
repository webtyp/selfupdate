# Check Flow

When `Checker.Check(state)` runs (either during `selfupdate install` or when the app calls `POST /check`), it queries the latest GitHub Release and verifies five cryptographic and version invariants before accepting the release. Every branch is verified in `tests/check_test.go` and `tests/keyless_check_test.go`.

```mermaid
flowchart TD
    A[Check running version] --> B{Latest Release readable?}
    B -->|no| X1[Error: GitHub status or network]
    B -->|yes| C{Release tag newer<br/>than running version?}
    C -->|no| N1[Nothing to do]
    C -->|yes| D{Tag marked as failed?}
    D -->|yes| N2[Nothing to do<br/>a failed version is never retried]
    D -->|no| K{checksums.txt.sigstore.json<br/>in the Release?}
    K -->|yes| KV{keyless.Verify: signed by<br/>ReleaseOf Repo for this tag?}
    KV -->|no| X6[keyless.ErrSignature]
    KV -->|yes| KM{manifest.txt listed<br/>in checksums.txt?}
    KM -->|no| X7[checksum mismatch]
    KM -->|yes| G
    K -->|no| L{update.pub present?<br/>D41 migration}
    L -->|no| X8[ErrUnsigned]
    L -->|yes| E{manifest.txt and manifest.sig<br/>in the Release?}
    E -->|no| X2[ErrNoAsset]
    E -->|yes| F{Signature valid<br/>with update.pub?}
    F -->|no| X3[ErrManifestSignature]
    F -->|yes| G{Manifest version<br/>equals the tag?}
    G -->|no| X4[ErrVersionMismatch]
    G -->|yes| H{compose.yaml in the Release<br/>and equal to the signed digest?}
    H -->|no asset| X2
    H -->|different| X5[ErrComposeMismatch]
    H -->|yes| OK[Available: image and compose]
```

## Step-by-Step Walkthrough

1. **Fetch the latest GitHub Release:** Calls `Releases.Latest()`. If GitHub returns a non-200 HTTP status (such as `401`, `403`, or `404`) or the network is unreachable, returns `ErrGitHubStatus` or the transport error.
2. **Compare semantic versions:** If `state.Version` is non-empty and not older than `Release.Tag` (`!update.IsOutdated`), returns `ok = false, err = nil` (nothing to update). On first install (`state.Version == ""`), any release is treated as newer.
3. **Skip known-bad versions:** Checks `state.HasFailed(Release.Tag)`. If this tag previously failed a migration or health check on this server, returns `ok = false, err = nil` so the broken release is never retried.
4. **Verify the keyless signature first (D41):** When the Release carries `checksums.txt.sigstore.json`, calls `keyless.Verify(checksums.txt, bundle, update.ReleaseOf(Repo), tag)`: the bundle must be issued to the app repository's `release.yml` running for this tag. Then `update.ManifestOfChecksums` parses `manifest.txt` only if its digest is the one listed in the signed `checksums.txt`.
5. **D41 migration:** A Release without the bundle is accepted only on a server that still has `update.pub`: `update.VerifyManifest(text, manifest.sig, PublicKey)` (`update.ErrManifestSignature` if forged). Without `update.pub` it returns `ErrUnsigned`.
6. **Check tag-to-manifest binding:** Verifies that `Manifest.Version == Release.Tag`. If someone copied a valid manifest from `v1.0.0` onto a `v1.1.0` release tag, returns `ErrVersionMismatch`.
7. **Verify `compose.yaml` digest:** Downloads `compose.yaml` (`ErrNoAsset` if missing) and checks its SHA-256 digest against the signed manifest via `Manifest.CheckCompose(compose)` (`update.ErrComposeMismatch` if altered). Only when all checks pass does `Check` return `Update{Manifest, Compose}, true, nil`.
