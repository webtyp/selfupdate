# Tests

| Test | Rule |
|---|---|
| [TestApply_BackupFails](../tests/apply_test.go) | If pre-switch database backup fails, `Apply` aborts without pulling or switching. |
| [TestApply_FirstInstallUnhealthy](../tests/apply_test.go) | Unhealthy first install without previous image records failed version and returns `ErrUnhealthy`. |
| [TestApply_Healthy](../tests/apply_test.go) | Healthy `Apply` backs up, pulls, migrates, switches, and persists updated `State`. |
| [TestApply_KeepsLastBackups](../tests/apply_test.go) | `Apply` prunes old dumps beyond `Keep`. |
| [TestApply_MigrateFails](../tests/apply_test.go) | Failed migration restores previous `compose.yaml`, records failed version, and returns `ErrMigrate`. |
| [TestApply_PullFails](../tests/apply_test.go) | Failed image pull aborts without changing `compose.yaml` or `State`. |
| [TestApply_RollbackFails](../tests/apply_test.go) | Failed rollback after unhealthy switch returns both `ErrUnhealthy` and `ErrRollback`. |
| [TestApply_SwitchFailsCountsAsUnhealthy](../tests/apply_test.go) | Failed `Switch` triggers rollback and returns `ErrUnhealthy`. |
| [TestApply_Unhealthy](../tests/apply_test.go) | Unhealthy new version rolls back to previous image and `compose.yaml`. |
| [TestSupervisor_BackupFails](../tests/backup_test.go) | Failed `Supervisor.Backup` records error message and restores prior phase. |
| [TestSupervisor_BackupKeepsAvailable](../tests/backup_test.go) | `Supervisor.Backup` preserves `PhaseAvailable` after completing. |
| [TestSupervisor_BackupNoState](../tests/backup_test.go) | `Supervisor.Backup` succeeds even before `state.json` exists. |
| [TestSupervisor_BackupPrunes](../tests/backup_test.go) | `Supervisor.Backup` prunes old dumps beyond `Keep`. |
| [TestSupervisor_BackupWhileBusy](../tests/backup_test.go) | `Supervisor.Backup` returns `ErrBusy` while another operation runs. |
| [TestSupervisor_BackupWritesDump](../tests/backup_test.go) | `Supervisor.Backup` writes SQL dump to `backups/`. |
| [TestCheck_Available](../tests/check_test.go) | `Checker.Check` returns `ok=true` for a newer signed release. |
| [TestCheck_ComposeAltered](../tests/check_test.go) | Altered `compose.yaml` fails digest verification. |
| [TestCheck_ComposeMissing](../tests/check_test.go) | Missing `compose.yaml` asset fails `Check`. |
| [TestCheck_Failed](../tests/check_test.go) | Previously failed version in `State.Failed` is skipped. |
| [TestCheck_FirstInstall](../tests/check_test.go) | Empty `State` accepts the latest signed release. |
| [TestCheck_KeylessRefuses](../tests/keyless_check_test.go) | D41: a forged bundle, another repo's signature, a manifest or compose not in the signed checksums, no repo, or no signature and no `update.pub` is refused. |
| [TestCheck_KeylessReleaseOfTheAppWorkflow](../tests/keyless_check_test.go) | D41: a release signed keyless by the app repository's release workflow for its tag is accepted without `update.pub`. |
| [TestInstall_KeylessReleaseLeavesNoPublicKey](../tests/keyless_check_test.go) | D41: a keyless install leaves no `update.pub` and removes an old one. |
| [TestCheck_LatestFails](../tests/check_test.go) | Release lookup failure returns error. |
| [TestCheck_NoSignature](../tests/check_test.go) | Missing signature asset is rejected. |
| [TestCheck_NotNewer](../tests/check_test.go) | Same or older version returns `ok=false, err=nil`. |
| [TestCheck_VersionMismatch](../tests/check_test.go) | Tag-to-manifest version mismatch returns `ErrVersionMismatch`. |
| [TestCheck_WrongKey](../tests/check_test.go) | Signature from wrong key is rejected before trusting manifest. |
| [TestCompose_Backup](../tests/compose_test.go) | `Compose.Backup` invokes `docker compose exec -T db sh -c ...`. |
| [TestCompose_HealthURL](../tests/compose_test.go) | `Compose.HealthURL` returns `https://app:8443/health` inside compose and `https://<LAN_ADDRESS>:443/health` on the host. |
| [TestCompose_Logs](../tests/compose_test.go) | `Compose.Logs` runs `docker compose logs --tail <n> <service>` and returns trimmed output. |
| [TestCompose_Migrate](../tests/compose_test.go) | `Compose.Migrate` runs one-off `migrate` service with `APP_IMAGE` and `DOCKER_CONFIG`. |
| [TestCompose_Pull](../tests/compose_test.go) | `Compose.Pull` invokes `docker pull` with `DOCKER_CONFIG`. |
| [TestCompose_RunFails](../tests/compose_test.go) | Non-zero command exit surfaces error with stderr. |
| [TestCompose_ServiceHealthy](../tests/compose_test.go) | `Compose.ServiceHealthy` parses `docker compose ps --format json` (NDJSON and array) for `healthy`. |
| [TestCompose_Switch](../tests/compose_test.go) | `Compose.Switch` updates `APP_IMAGE` in `.env` and recreates `app`. |
| [TestCompose_SwitchAddsMissingKey](../tests/compose_test.go) | `Compose.Switch` appends `APP_IMAGE` when missing from `.env`. |
| [TestComposeFile_AcceptsRepoSymbols](../tests/composefile_test.go) | `ComposeFile` accepts valid app, domain, and repo values. |
| [TestComposeFile_DatabaseName](../tests/composefile_test.go) | Database name replaces dashes with underscores. |
| [TestComposeFile_Golden](../tests/composefile_test.go) | `ComposeFile` output matches golden `compose.golden.yaml`. |
| [TestComposeFile_NameCheckedFirst](../tests/composefile_test.go) | Invalid app name fails before checking domain or repo. |
| [TestComposeFile_RejectsDomain](../tests/composefile_test.go) | Invalid domain returns `ErrAppDomain`. |
| [TestComposeFile_RejectsName](../tests/composefile_test.go) | Invalid app name returns `ErrAppName`. |
| [TestComposeFile_RejectsRepo](../tests/composefile_test.go) | Invalid repo returns `ErrAppRepo`. |
| [TestComposeFile_UsesLayoutNames](../tests/composefile_test.go) | Generated compose uses constants from `layout.go`. |
| [TestServer_ID](../tests/composefile_test.go) | Server identity helper formats expected ID. |
| [TestGitHub_Download](../tests/github_test.go) | `GitHubReleases.Download` downloads release asset with auth header. |
| [TestGitHub_Latest](../tests/github_test.go) | `GitHubReleases.Latest` fetches latest release metadata. |
| [TestGitHub_NotFound](../tests/github_test.go) | Missing release returns error. |
| [TestHandler_ApplyAccepted](../tests/handler_test.go) | `POST /apply` with available update returns `202 Accepted`. |
| [TestHandler_ApplyNothing](../tests/handler_test.go) | `POST /apply` with nothing pending returns `409 Conflict`. |
| [TestHandler_Check](../tests/handler_test.go) | `POST /check` returns `200 OK` with updated status. |
| [TestHandler_CheckFails](../tests/handler_test.go) | `POST /check` error returns `502 Bad Gateway`. |
| [TestHandler_EmptyTokenDeniesAll](../tests/handler_test.go) | Empty supervisor token denies all requests with `401`. |
| [TestHandler_NoToken](../tests/handler_test.go) | Missing Authorization header returns `401`. |
| [TestHandler_Status](../tests/handler_test.go) | `GET /status` returns `200 OK` with JSON status. |
| [TestHandler_UnknownPath](../tests/handler_test.go) | Unknown path returns `404 Not Found`. |
| [TestHandler_WrongMethod](../tests/handler_test.go) | Wrong HTTP method returns `405 Method Not Allowed`. |
| [TestHandler_WrongToken](../tests/handler_test.go) | Invalid bearer token returns `401`. |
| [TestDecodePublicKey_RawAndBase64](../tests/install_test.go) | Public key decoder accepts raw PEM/DER and base64. |
| [TestExistingAppDir](../tests/install_test.go) | `ExistingAppDir` finds an already-installed app folder from its `compose.yaml`. |
| [TestInstall_DBUnhealthyLogsDB](../tests/install_test.go) | `Install` aborts with `ErrDBUnhealthy` and logs `db` output without running `Migrate` when `db` never becomes healthy. |
| [TestInstall_LeavesTheTypedSudoRule](../tests/install_test.go) | Under `sudo`, `Install` leaves one validated 0440 sudoers line for `SUDO_USER` allowing exactly `selfupdate install <owner/repo>`; never for root, a name that is not a plain user, or a binary others can write (D39, S1). |
| [TestUpdateSelf_NewerSignedReleaseReplacesAndRelaunches](../tests/selfupgrade_test.go) | A newer signed `selfupdate` release replaces the running binary and relaunches it (D40). |
| [TestUpdateSelf_NeverGoesBack](../tests/selfupgrade_test.go) | The same or an older release, or a `dev` build, never replaces the binary (S3). |
| [TestUpdateSelf_RefusesWritableUnsignedAndRollsBack](../tests/selfupgrade_test.go) | A binary others can write or an unsigned release leave it untouched; a new binary that does not start is rolled back. |
| [TestRootOnlyWritable_RefusesAUserFile](../tests/selfupgrade_test.go) | A binary owned by a normal user is refused (S1). |
| [TestInstall_ProvisionsAndStarts](../tests/install_test.go) | `Install` provisions secrets, `docker/config.json`, compose, `.env`, migrates, and starts stack. |
| [TestInstall_Unhealthy](../tests/install_test.go) | `Install` returns `ErrUnhealthy` and logs `app` output when app never becomes healthy. |
| [TestInstall_ValidationErrors](../tests/install_test.go) | `Install` validates repo, key, and required tokens. |
| [TestInstall_WaitsForDBHealthyBeforeMigrate](../tests/install_test.go) | `Install` polls `db` health before `Migrate` and logs each stage with elapsed seconds. |
| [TestOpenSupervisor_AndBackupLoop](../tests/serve_test.go) | `OpenSupervisor` loads secrets/state and runs periodic backup loop. |
| [TestOpenSupervisor_MissingFiles](../tests/serve_test.go) | `OpenSupervisor` fails clearly when required secret files are missing. |
| [TestState_Corrupt](../tests/state_test.go) | Corrupt `state.json` returns parse error. |
| [TestState_HasFailed](../tests/state_test.go) | `State.HasFailed` reports whether a version is in `Failed`. |
| [TestState_MissingFile](../tests/state_test.go) | Missing `state.json` returns `os.ErrNotExist`. |
| [TestState_RoundTrip](../tests/state_test.go) | `State.Save` and `LoadState` round-trip all fields. |
| [TestInstall_UnsignedSupervisorWritesNothing](../tests/supervisor_image_test.go) | Unsigned supervisor image aborts before writing files. |
| [TestResolveSupervisorImage_Refuses](../tests/supervisor_image_test.go) | `ResolveSupervisorImage` refuses unsigned or mismatched images. |
| [TestResolveSupervisorImage_SignedPinnedImage](../tests/supervisor_image_test.go) | `ResolveSupervisorImage` returns pinned digest for signed release. |
| [TestSupervisor_ApplyHealthy](../tests/supervisor_test.go) | `Supervisor.Apply` updates state and returns to `PhaseIdle`. |
| [TestSupervisor_ApplyNothing](../tests/supervisor_test.go) | `Supervisor.Apply` without available version returns `ErrNothingToApply`. |
| [TestSupervisor_ApplyUnhealthy](../tests/supervisor_test.go) | `Supervisor.Apply` enters `PhaseRolledBack` on unhealthy switch. |
| [TestSupervisor_CheckError](../tests/supervisor_test.go) | `Supervisor.Check` records error and returns to `PhaseIdle`. |
| [TestSupervisor_CheckFindsVersion](../tests/supervisor_test.go) | `Supervisor.Check` enters `PhaseAvailable` when update exists. |
| [TestSupervisor_CheckNothingNewer](../tests/supervisor_test.go) | `Supervisor.Check` returns to `PhaseIdle` when up to date. |
| [TestSupervisor_StartsIdle](../tests/supervisor_test.go) | `NewSupervisor` starts in `PhaseIdle`. |
| [TestTarget_AsksForTheServerSSHAndSavesIt](../tests/server_ssh_test.go) | Without `SERVER_SSH`, `Check` asks for it (input, not secret; refuses an ssh option, a server without user and root) and saves it. |
| [TestTarget_CheckNamesWhatTheServerLacks](../tests/server_ssh_test.go) | A server that is off, or a project without GitHub repository, is named by `Check` before a version is built. |
| [TestTarget_PreparesANewServerWithTheAdministratorsPassword](../tests/target_prepare_test.go) | D47: without the user, the program or the permission, `Check` asks for the administrator's user and then the password, which reaches `sudo` through the standard input and appears in no argument or log. |
| [TestTarget_CheckListsTheGitHubTokenAfterThePassword](../tests/target_prepare_test.go) | What comes after the password is already in the list. |
| [TestTarget_PasswordTheServerRefuses](../tests/target_prepare_test.go) | A wrong password, a user without `sudo` and a failed installer are told apart; a password of two lines never reaches the server. |
| [TestTarget_CheckSaysHowToLetThisComputerIn](../tests/target_prepare_test.go) | Tailscale rules, a missing SSH key and a server that is off are each a step with its link or command. |
| [TestTarget_AnAdministratorTailscaleRefusesIsTypedAgain](../tests/target_prepare_test.go) | An administrator that Tailscale refuses is asked again, with the rule to add at hand. |
| [TestTarget_CheckDoesNotWaitForTheApprovalOfTailscale](../tests/target_prepare_test.go) | A connection held for approval is reported at once with its link. |
| [TestTarget_CheckAsksForTheGitHubTokenOnlyForANewServer](../tests/server_ssh_test.go) | A new server needs a GitHub token that can download the app; one that runs it keeps its own. |
| [TestTarget_InstallVersionSendsNoKeyToAServerThatHasThem](../tests/server_ssh_test.go) | `InstallVersion` runs exactly the command line the sudo rule allows, sends no key and makes none. |
| [TestTarget_InstallVersionHandsANewServerItsKeys](../tests/server_ssh_test.go) | The keys a server says it lacks go through the command's input, never its arguments or the log. |
| [TestTarget_InstallVersionTellsWhyItIsNotInstalled](../tests/server_ssh_test.go) | Only the version the server confirms counts as installed; every other end says why. |
| [TestTarget_RunningVersion](../tests/server_ssh_test.go) | Target RunningVersion |
| [TestGitHub_CheckServerToken](../tests/server_ssh_test.go) | The server's GitHub token must be classic with `repo` and `read:packages`. |
| [TestReinstall_NewerVersionCopiesTheDatabaseFirst](../tests/reinstall_test.go) | Repeating `install` with a newer version copies the database before it changes anything and keeps `LAN_ADDRESS`. |
| [TestReinstall_VersionThatFailsIsTakenBackOnce](../tests/reinstall_test.go) | A version that does not answer is taken back and is not tried again; the next one installs. |
| [TestReinstall_SameVersionTouchesNoData](../tests/reinstall_test.go) | Repeating `install` with the running version does not migrate or switch. |
| [TestInstallInput_TravelsAndNeverShowsAValue](../tests/reinstall_test.go) | The keys arrive whole through the input; a malformed line is refused without repeating it. |
| [TestApply_LeavesAloneAnAppSomeoneElseSwitched](../tests/apply_test.go) | The supervisor and `install` never switch the same app twice or back to an older version. |
| [TestTarget_Check_Secrets](../tests/target_test.go) | `Target.Check` verifies required secret files exist. |
| [TestTarget_Validation](../tests/target_test.go) | `NewTarget` validates `RootDir` and target configuration. |
| [TestReleaseWorkflowIsInSync](../tests/workflow_sync_test.go) | `.github/workflows/release.yml` matches `gorelease.BinaryRelease`. |
| [TestRestore_StepsInOrder](../tests/restore_test.go) | `Applier.Restore` runs `Backup`, `StopService(app)`, `RecreateEmptyDatabase`, `LoadSQL(file)`, `LoadSQL(AppUserGrantsSQL)`, `Migrate`, `Switch`, and `Healthy` in order. |
| [TestRestore_FailedLoadPutsBackPreviousDatabase](../tests/restore_test.go) | If loading the SQL file fails after dropping the database, `Restore` performs one rescue pass with the pre-restore backup and returns `ErrRestoreFailed`. |
| [TestRestore_RejectsFileOutsideBackups](../tests/restore_test.go) | Paths outside `backups/`, non-`.sql` extensions, and missing files return `ErrRestoreFileNotInBackups` without calling `Engine`. |
| [TestRestore_BusyWhileApplying](../tests/restore_test.go) | `Supervisor.Restore` returns `ErrBusy` while another operation is running. |
| [TestHandler_Restore](../tests/restore_test.go) | `POST /restore` returns `401` without token and with the app's `supervisor_token` (S4), and `200` with the restore token and a backup file. |
| [TestInitDBSQL_SameTextAfterSplit](../tests/restore_test.go) | `InitDBSQL` produces the exact same SQL after splitting into `createAppUserSQL` and `AppUserGrantsSQL`. |
| [TestUpdates_ApplyIsSavedOnSQLAfterTheMigration](../tests/updates_migrate_test.go) | After `updates/migrate`, «Check now» and «Apply update» are saved on SQLite (the memory store hid a missing table). |
| [TestUpdates_ReadReturnsStatus](../tests/updates_test.go) | `SoftwareUpdate.Read` returns a single row with running version, waiting version, and phase. |
| [TestUpdates_ReadWhenUpdateServiceDown](../tests/updates_test.go) | `SoftwareUpdate.Read` returns `ErrUpdateServiceDown` when `UpdateStatus` fails. |
| [TestUpdates_TaskAppliesWhenNobodyIsSignedIn](../tests/updates_test.go) | Periodic task applies a waiting update when `signedInBrowserCount()` is `0`. |
| [TestUpdates_TaskWaitsWhileSomeoneIsSignedIn](../tests/updates_test.go) | Periodic task skips applying while browsers are signed in. |
| [TestUpdates_ApplyButtonWorksWhileSomeoneIsSignedIn](../tests/updates_test.go) | `SoftwareUpdateApply.Create` applies the waiting update even when browsers are signed in. |
| [TestUpdates_ApplyNothingPending](../tests/updates_test.go) | `SoftwareUpdateApply.Create` returns `ErrNothingPending` when phase is `idle`. |
| [TestUpdates_SupervisorClient](../tests/updates_test.go) | `SupervisorClient` sends `Authorization: Bearer` token and maps 401/transport errors to `ErrUpdateServiceDown`. |
| [TestUpdates_ScreensValidate](../tests/updates_test.go) | Every screen returned by `updates/ui.Screens` passes `Validate()`. |
| [TestUpdates_NoPeriodicCheckWithoutASupervisor](../tests/updates_test.go) | Without SUPERVISOR_TOKEN (development) no periodic update check is scheduled; under the supervisor it is (C12). |
| [TestHostRuleAndNFTables](../tests/host_test.go) | `HostRule` and `RenderNFTables` enforce D5 typed sudoers and firewall rules with/without Tailscale and LAN HTTPS. |
| [TestHostComposeFile](../tests/host_test.go) | `HostComposeFile` defines the shared `cloudflared` stack on the external `webtyp-edge` network (D6). |
| [TestHostBootstrapScriptInSync](../tests/host_test.go) | `scripts/install.sh` stays in sync with `InstallScriptSh()` and parses cleanly with `bash -n` (D2). |
| [TestSNIProxyRoutesTwoTLSAppsWithoutTerminatingTLS](../tests/host_sni_test.go) | `SNIProxy` routes two TLS domains to distinct backends by peeking ClientHello SNI without terminating TLS (D9). |
| [TestHostProvisioningInDebian13VM](../tests/host_vm_test.go) | Live Debian 13 KVM integration test (`WEBTYP_VM_TEST=1`): runs `selfupdate host` twice (root, then `deploy` via `sudo -n`) and verifies all D1/D5/D6/D9 invariants. |
| [TestInstallPutsDockerWithoutCuttingBridges](../tests/docker_vm_test.go) | `selfupdate install` on a Debian 13 without Docker installs it; traffic across a network bridge (virtual machines) never stops, and a second install does not restart Docker. Needs `WEBTYP_VM_TEST=1`. |
| [TestInstall_WithoutTunnelTokenStartsNoTunnel](../tests/no_tunnel_test.go) | Without a tunnel token the app is installed for the local network only: `docker compose` starts no `cloudflared`. |
| [TestTargetInstallsOverRealSSH](../tests/install_ssh_vm_test.go) | Against a real Debian 13 over SSH: the administrator's password prepares it (repeating it is safe) and adds the key of a computer that sends its versions, the created user can run only the install, and neither the password nor the keys appear in any log. Needs `WEBTYP_VM_TEST=1`. |
| [TestReceive_InstallsWhatAPublisherSigned](../tests/sent_test.go) | A version sent by a publisher copies the database, loads the image, migrates and switches; GitHub's next version installs over it and no temporary file stays. |
| [TestReceive_VersionThatFailsIsTakenBackOnce](../tests/sent_test.go) | A sent version that does not answer is taken back, and sending it again is `ErrFailedBefore`. |
| [TestReceive_RefusesEverythingElse](../tests/sent_test.go) | An unknown signer, an old version, another app, other services, an altered or cut package and an image with another name run nothing on the server. |
| [TestReceive_SaysWhichVersionRuns](../tests/sent_test.go) | Receive SaysWhichVersionRuns |
| [TestTarget_DirectSendsTheVersionItBuilt](../tests/server_ssh_test.go) | A computer that builds its versions sends them with the one allowed command, asks for the administrator when its key is not in the server, and for GitHub when the app is not installed. |
