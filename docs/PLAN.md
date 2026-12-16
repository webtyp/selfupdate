# Plan — S4d: módulo «Actualizaciones» de la app (`selfupdate/updates`) y `selfupdate restore` (D24)

> Léase `AGENTS.md` en la raíz del repo antes de tocar algo. Ejecución local; no preguntes, no publiques, no abras PR. **Plan de arquitectura: el dueño lo revisa (🔵) antes de ejecutarlo.**

**Qué es.** El supervisor (`selfupdate.Supervisor`, contenedor propio con Docker) ya verifica, aplica y vuelve atrás; habla HTTP con token (`PathStatus` GET, `PathCheck` POST, `PathApply` POST; `supervisor.go:30`). Falta lo que ve el administrador de la clínica: una pantalla «Actualizaciones» dentro de la app, con permiso propio y un contador en el menú (D4, D5, D6, D11, D18, D19 de [SELFHOST_DEPLOY_MASTER_PLAN](https://github.com/webtyp/webtyp/blob/main/docs/SELFHOST_DEPLOY_MASTER_PLAN.md)). Decisiones del dueño (2026-12-16, master de ejecución): **D22** el número de navegadores conectados lo da `appkit` (`backend.Deps.SignedInBrowserCount`, paso 81); **D25** el módulo declara `Uses: []model.ModuleUse{model.ManagesEverything}` y `rbac` lo hace cumplir (paso 80): solo el administrador lo ve. **Parte 2** de este plan: **D24** `selfupdate restore`.

## Ecosystem search (api-design, paso 0)

Buscado: `grep -rn "ActiveClients\|software_update\|Actualizaciones" /home/cesar/Dev/Project/webtyp /home/cesar/Dev/Project/veltylabs --include=*.go` → nada. Existe el patrón «lectura/comando sin tabla» en `veltylabs/modules/room_layout` (`BoardRoomModel`, `RoomShiftCancellationModel`: `Allow: model.Read` con regla `Read`, y `Create` como comando). **Nuevo paquete `selfupdate/updates`**, reutilizando el patrón; no se crea librería nueva.

## Design gate

1. **Prior art:** módulos con modelos de solo lectura y reglas de negocio (`room_layout/rule_board_room_read.go`).
2. **Nombres (novice test):** `updates` (paquete), `SoftwareUpdate` (estado: versión actual, versión nueva, fase, mensaje), `SoftwareUpdateCheck` («Buscar ahora»), `SoftwareUpdateApply` («Aplicar»), `UpdateService` (lo que la app le pide al supervisor: `UpdateStatus`, `CheckForUpdate`, `ApplyUpdate`), `SupervisorClient` (lo implementa por HTTP). Nada de `Manager`/`Service`.
3. **Ledger de complejidad:** 1 interfaz de 3 métodos (`UpdateService`), 3 modelos, 3 reglas, 1 pantalla, 1 cliente HTTP de ~40 líneas.
4. **Dónde vive:** subpaquete de `selfupdate` (el repo ya es «lo del servidor propio»); la raíz `selfupdate` (que importa Docker) **no** la importa la app: solo `selfupdate/updates` y `updates/ui`.
5. **Qué borra:** la idea de TUI/CLI para aplicar (D4); `DESPLIEGUE_WINDOWS.md` §5 y B2 de `MASTER.md` (los borra el paso S7, no este plan).

## Archivos (planos; el único subdirectorio permitido es `ui/`)

`selfupdate/updates/`:

| Archivo | Contenido |
|---|---|
| `definition.go` | tres `model.Definition` y `var Definition = model.ModuleDefinition{Name: "software_update", Uses: []model.ModuleUse{model.ManagesEverything}, Entities: []model.Definition{SoftwareUpdateModel, SoftwareUpdateCheckModel, SoftwareUpdateApplyModel}}` (forma de `room_layout/definition.go:326`; `Uses` = D25) |
| `definition_gen.go` | lo escribe `definitionc` (nunca a mano) |
| `interfaces.go` | `type UpdateService interface { UpdateStatus() (UpdateStatus, error); CheckForUpdate() error; ApplyUpdate() error }` (lo que la app pide al supervisor); `type UpdateStatus struct{ RunningVersion, WaitingVersion string; Phase, Message string }` (JSON `version`, `available`, `phase`, `message`) (copia de `selfupdate.Status`: la app no importa la raíz) |
| `errors.go` | `ErrNoUpdateService = errors.New("updates: the update service is not configured")`, `ErrNoSignedInBrowserCount = errors.New("updates: the count of signed-in browsers is required")`, `ErrNoDatabase = errors.New("updates: the database and the id generator are required")`, `ErrUpdateServiceDown = errors.New("updates: the update service does not answer")`, `ErrNothingPending = errors.New("updates: no version is waiting to be applied")`, (sin error de permisos: quién entra lo decide RBAC con `Definition.Uses`, D25; las reglas no miran roles) |
| `module.go` | `type Module struct{ service UpdateService; signedInBrowserCount func() int; store crud.Store; tenantID string }`; `func New(db *orm.DB, ids model.IDGenerator, service UpdateService, signedInBrowserCount func() int, tenantID string) (*Module, error)`: `service == nil` → `ErrNoUpdateService`; `signedInBrowserCount == nil` → `ErrNoSignedInBrowserCount` (nunca se cambia por un 0: `backend.Deps.SignedInBrowserCount` nunca es nil, D22); `db == nil` o `ids == nil` → `ErrNoDatabase`; `store: orm.TenantStore(db, tenantID, ids)`; y los métodos que `model.ModuleNaming` exige: copiar los de `veltylabs/modules/room_layout/module.go` cambiando solo el nombre del módulo |
| `store.go` | `func (m *Module) StoreSoftwareUpdateCheck() crud.Store { return m.store }` y `StoreSoftwareUpdateApply()` igual (forma de `room_layout/store.go:46`) |
| `rule_software_update_read.go` | `func (p *SoftwareUpdate) Read(a crud.CurrentUser, filter *SoftwareUpdate, args crud.ReadArgs, m *Module) (model.ModelSlice, error)`: llama `m.service.UpdateStatus()`, devuelve una lista de **una** fila; error de red → `ErrUpdateServiceDown` |
| `rule_software_update_check_create.go` | `func (p *SoftwareUpdateCheck) Create(a crud.CurrentUser, tx crud.Tx, m *Module) (crud.RuleAnswer, error)`: `p.RequestedBy = a.UserID` y `p.RequestedAt = time.NowNano()` (`webtyp.com/time`); `m.service.CheckForUpdate()`; devuelve `crud.ApplyAndPublish()` (guarda la fila) (como `rule_room_shift_cancellation_create.go`) |
| `rule_software_update_apply_create.go` | ídem con `m.service.ApplyUpdate()`; sin versión pendiente → `ErrNothingPending`. Con clientes conectados **aplica igual** (la pantalla solo la ve quien tenga el permiso: el administrador, D5) |
| `tasks.go` | `func (m *Module) Tasks() []schedule.Task` → `{Name: "check", When: schedule.Cron("*/5 * * * *"), Run: m.applyWhenNobodyIsSignedIn}` (misma forma que `business_calendar/sync_schedule.go`; importa `webtyp.com/schedule` y `webtyp.com/time`). `applyWhenNobodyIsSignedIn(now time.Unix) error`: `CheckForUpdate()`; luego `UpdateStatus()`; si `WaitingVersion != ""` y `m.signedInBrowserCount() == 0` → `ApplyUpdate()` (D5: cero clientes se aplica sola, D6: revisión sin bloquear). Un fallo del supervisor devuelve el error (appkit lo registra; nunca llega a un usuario) |
| `supervisor_client.go` | `type SupervisorClient struct{ URL, Token string; Client *http.Client }` (implementa `UpdateService` por HTTP), `func NewSupervisorClient(url, token string) *SupervisorClient`, `const SupervisorURL = "http://selfupdate:8080"`, y los tres métodos contra `/status`, `/check`, `/apply` con cabecera `Authorization: Bearer <token>` (nombres de ruta como constantes locales con el mismo valor que `selfupdate.PathStatus` etc.; 409 de `/apply` → `ErrNothingPending`; 502/transporte → `ErrUpdateServiceDown`) |
| `lang.json` | lo escribe `langc sync .` |
| `ui/` | `Screens(d view.BrowserDeps) []view.Screen` con **una** pantalla `ID = "software_update"`, `Label lang.Text = "Updates"`, `Permission: model.ResourceOf(&updates.SoftwareUpdateModel)`, `Component` con: versión actual, versión disponible, fase en palabras, botones «Check now» (`SoftwareUpdateCheck`) y «Apply update» (`SoftwareUpdateApply`, solo visible con fase `available`); el mensaje de error del servidor se muestra con el aviso de la plataforma (`app-modules`: `UseNotifier`), no con línea propia. `ui/buildassets/svg.go`: ícono `software_update` (flecha circular) |

Modelos (campos exactos):

```go
var SoftwareUpdateModel = model.Definition{
	Name: "software_update", Wire: true, Allow: model.Read, Rules: model.Rules{Read: model.AddMyBusinessRule},
	Fields: model.Fields{
		{Name: "version", Type: model.Text(), OmitEmpty: true},
		{Name: "available", Type: model.Text(), OmitEmpty: true}, // "" = nada pendiente: el contador del menú se enciende si no está vacío
		{Name: "phase", Type: model.Text(), OmitEmpty: true},     // idle|checking|available|applying|rolled_back|backing_up
		{Name: "message", Type: model.Text(), OmitEmpty: true},
	},
}
// SoftwareUpdateCheckModel es cada «Buscar ahora» que pidió alguien: queda guardado (quién y cuándo), como
// online_reservation guarda cada pedido. definitionc no acepta Create sin clave primaria con DB.
var SoftwareUpdateCheckModel = model.Definition{
	Name: "software_update_check", Allow: model.Create, Rules: model.Rules{Create: model.AddMyBusinessRule},
	Fields: model.Fields{
		{Name: "id", Type: model.Text(), DB: &model.FieldDB{PK: true}, OmitEmpty: true},
		{Name: "tenant_id", Type: model.Text(), NotNull: true, ServerOnly: true},
		{Name: "requested_by", Type: model.Text(), OmitEmpty: true, ServerOnly: true}, // la regla pone a.UserID
		{Name: "requested_at", Type: model.NanoTime(), OmitEmpty: true, ServerOnly: true},
	},
}

// SoftwareUpdateApplyModel es cada «Aplicar» que pidió alguien, guardado igual (Name "software_update_apply",
// mismos cuatro campos).
```

**Corrección 2026-12-16** (la primera ejecución chocó con `definitionc`): el plan decía que `room_layout` tenía comandos sin tabla; no es así, `room_shift_cancellation` tiene tabla (su clave lleva `DB`). Los pedidos se guardan como filas.

## Contador en el menú (D4)

El menú es `view.Screen` (dato). La burbuja se pone con el mecanismo que el paso 54 deja listo (`layout.Badged` en el ícono del módulo; `appkit` da la burbuja a módulos que la declaran). **Este plan no inventa otro**: el planificador agrega a este archivo la etapa 6 («burbuja: `available != ""`») cuando el 54 esté ejecutado; hasta entonces el módulo se entrega sin contador y se anota en el master.

## Etapas (commit tras cada una; `gotest` verde al terminar cada una)

1. **Diagrama y pruebas rojas.** `docs/diagrams/UPDATES.md` (contexto, `flowchart TD`: Status → Check → Apply, con las ramas «supervisor caído», «sin pendiente», «tarea sin nadie conectado», «tarea con alguien conectado: espera», «botón con alguien conectado») y `tests/updates_test.go` con un `fakeUpdateService` (campos `status updates.UpdateStatus; err error; applied int`) y `signedInBrowsers int` (lo que devuelve la función que recibe `New`):
   - `TestUpdates_ReadReturnsStatus`: servicio `{RunningVersion:"v1.2.0", WaitingVersion:"v1.3.0", Phase:"available"}` → lectura devuelve una fila con esos tres valores.
   - `TestUpdates_ReadWhenUpdateServiceDown`: `err = errors.New("dial")` → `ErrUpdateServiceDown`.
   - `TestUpdates_TaskAppliesWhenNobodyIsSignedIn`: `WaitingVersion:"v1.3.0"`, `signedInBrowsers = 0` → tras `Tasks()[0].Run(now)`, `applied == 1`.
   - `TestUpdates_TaskWaitsWhileSomeoneIsSignedIn`: `signedInBrowsers = 3` → `applied == 0` (queda pendiente para el botón).
   - `TestUpdates_ApplyButtonWorksWhileSomeoneIsSignedIn`: `signedInBrowsers = 3`, regla `Create` de `SoftwareUpdateApply` → `applied == 1`.
   - `TestUpdates_ApplyNothingPending`: fase `idle` → `ErrNothingPending`, `applied == 0`.
   - `TestUpdates_SupervisorClient`: `httptest.Server` que exige `Authorization: Bearer tok` y contesta `{"version":"v1","phase":"idle"}`; token malo → 401 → `ErrUpdateServiceDown`.
   Filas en `docs/TESTS.md` (`| [TestUpdates_ReadReturnsStatus](../tests/updates_test.go) | … |`). Las pruebas fallan (el código no existe): es lo esperado.
2. **Código del módulo** (tabla de archivos) hasta que pasen; `definitionc` en `selfupdate/updates` genera `definition_gen.go`.
3. **Pantalla** `updates/ui` + `GOOS=js GOARCH=wasm go build -tags browser -o /dev/null ./updates/ui` (compila para el navegador; **con `-o /dev/null`**).
4. **Traducciones:** `langc sync .` sin pendientes ni advertencias de reuso.
5. **Documentación:** `README.md` (≤150 líneas, 4 secciones de **documentation**) con el código completo para montar el módulo en una app:
   ```go
   // config/backend/backend.go
   {Name: updates.Definition.Name, Build: func(d backend.Deps) (model.ModuleNaming, error) {
       return updates.New(d.DB, d.IDs, backend.NewSupervisorClient(backend.SupervisorURL, env.Get("SUPERVISOR_TOKEN") /* webtyp.com/env lee SUPERVISOR_TOKEN_FILE */), d.SignedInBrowserCount, d.TenantID)
   }},
   ```
   (`backend.SupervisorURL = "http://selfupdate:8080"`, constante nueva de `updates/backend/supervisor_client.go` con el mismo valor que `layout.go` (servicio `selfupdate` + `SupervisorPort`); `d.SignedInBrowserCount` lo da `appkit`, D22: la app no cuenta nada). `docs/ARCHITECTURE.md`: 4 secciones; añadir la sección «App-side module». Quitar «S4d» de «pendiente» en `docs/ARCHITECTURE.md` si aparece.

## Parte 2 — `selfupdate restore` (D24): restaurar una copia de la base

**Para qué.** (1) PR4: la base de la clínica se arma en el PC del dev (`go run ./migrate` + `pastdb`) y se lleva hecha (GitLab, Discourse y Heroku se mudan igual). (2) Las copias diarias de `backups/` (D21/D30) hoy no tienen cómo restaurarse. Un solo comando para los dos casos.

**Cómo se usa** (en el servidor):
```bash
# el archivo va a /opt/<app>/backups/ (plano, de pg_dump --no-owner --no-privileges)
docker compose exec selfupdate selfupdate restore mjosefa-cms pa100t-2026-12-20.sql
```

**Flujo** (`docs/diagrams/RESTORE_FLOW.md`, primero): copia de seguridad de la base actual (la misma `applier.backup`) → detener `app` → recrear la base vacía → cargar el archivo con el usuario dueño → volver a dar los permisos al usuario `<db>_app` → migrar con la imagen actual (`Engine.Migrate(state.Image)`) → levantar `app` (`Engine.Switch(state.Image)`) → esperar salud (`waitHealthy`). Si cualquier paso falla tras borrar la base: se restaura **una vez** la copia de seguridad recién tomada por el mismo camino y se devuelve `ErrRestoreFailed` con los dos errores (`errors.Join`). Nunca dos intentos de rescate.

| Archivo | Cambio |
|---|---|
| `compose.go` | `Command` gana `Stdin io.Reader // nil = none`; `run` lo pasa a `cmd.Stdin`. Constantes: `argStop = "stop"`, `recreateEmptyDatabaseScript` y `loadSQLScript` (texto exacto en el bloque bajo esta tabla). Métodos nuevos de `Compose`: `StopService(service string) error` (`docker compose stop <service>`), `RecreateEmptyDatabase() error` (`exec -T db sh -c recreateEmptyDatabaseScript`), `LoadSQL(r io.Reader) error` (`exec -T db sh -c loadSQLScript` con `Stdin: r`) |
| `apply.go` | `Engine` gana `StopService(service string) error`, `RecreateEmptyDatabase() error`, `LoadSQL(r io.Reader) error`. Errores: `ErrRestoreFailed = errors.New("selfupdate: the restore failed; the previous database was put back")`, `ErrRestoreFileNotInBackups = errors.New("selfupdate: the file to restore must be a plain .sql file inside backups/")` |
| `install.go` | `InitDBSQL` se parte en dos para no repetir SQL: `createAppUserSQL(db, password)` (la línea `CREATE ROLE`) + `AppUserGrantsSQL(db string) string` (las seis líneas `GRANT`/`ALTER DEFAULT PRIVILEGES`, exportada porque la usa `restore`); `InitDBSQL` = una + otra, mismo texto que hoy (la prueba existente de `InitDBSQL` debe seguir pasando sin cambios) |
| `restore.go` (nuevo) | `func (a Applier) Restore(s State, file string) error` con el flujo de arriba; `file` es solo un nombre (`filepath.Base(file) == file`, termina en `.sql`, existe en `<Dir>/backups/`; si no → `ErrRestoreFileNotInBackups`). Tras `Load`: `a.Engine.LoadSQL(strings.NewReader(AppUserGrantsSQL(db)))` con `db := databaseName(filepath.Base(a.Dir))` (`composefile.go`: el mismo nombre con que el compose crea `POSTGRES_DB`; `a.Dir` es `AppDir(app)`) |
| `supervisor.go` | `PhaseRestoring Phase = "restoring"`; `func (s *Supervisor) Restore(file string) error` = `begin(PhaseRestoring)` (devuelve `ErrBusy` si hay otra cosa en curso) + `applier.Restore` + volver a `PhaseIdle`; ruta `PathRestore = "/restore"` (POST, cuerpo `{"file":"<nombre>"}`, misma autorización por token; 409 si ocupado, 400 si `ErrRestoreFileNotInBackups`, 502 si falla) |
| `cmd/selfupdate/main.go` | subcomando `restore <app> <file>`: lee `secrets/supervisor_token` de `AppDir(app)` y hace `POST http://127.0.0.1:`+`SupervisorPort`+`PathRestore` (así un solo proceso, el supervisor, toca la base: nunca una restauración a la vez que una actualización). Imprime la fase final; código de salida 1 si falla. `usage()` suma la línea |

```go
// recreateEmptyDatabaseScript runs inside the db container as the owner (POSTGRES_USER): drops the app's database and creates it empty.
recreateEmptyDatabaseScript = `psql -v ON_ERROR_STOP=1 -U "$POSTGRES_USER" -d postgres -c "DROP DATABASE IF EXISTS \"$POSTGRES_DB\" WITH (FORCE)" -c "CREATE DATABASE \"$POSTGRES_DB\""`
// loadSQLScript runs the SQL read from stdin into the app's database as the owner; it stops at the first error.
loadSQLScript = `psql -v ON_ERROR_STOP=1 -U "$POSTGRES_USER" -d "$POSTGRES_DB"`
```

Pruebas (`tests/restore_test.go`, con el `fakeEngine` de `tests/` extendido con `StopService`, `RecreateEmptyDatabase`, `LoadSQL` que registran el orden de llamadas):
- `TestRestore_StepsInOrder`: llamadas = `Backup, StopService(app), RecreateEmptyDatabase, LoadSQL(archivo), LoadSQL(permisos), Migrate(imagen), Switch(imagen)` y `Healthy` verdadero → `nil`.
- `TestRestore_FailedLoadPutsBackPreviousDatabase`: `LoadSQL` del archivo falla → se vuelve a `RecreateEmptyDatabase` + `LoadSQL(copia de seguridad)` + permisos + `Migrate` + `Switch`; error es `ErrRestoreFailed`.
- `TestRestore_RejectsFileOutsideBackups`: `"../x.sql"`, `"x.dump"`, archivo inexistente → `ErrRestoreFileNotInBackups`, ninguna llamada al motor.
- `TestRestore_BusyWhileApplying`: con `PhaseApplying` → `ErrBusy`.
- `TestHandler_Restore`: POST sin token → 401; con token y archivo válido → 200.
- `TestInitDBSQL_SameTextAfterSplit`: `InitDBSQL("acme_shop","pw")` == `createAppUserSQL(...)` + `AppUserGrantsSQL("acme_shop")` (y la prueba vieja sigue verde).
Filas en `docs/TESTS.md`; `docs/ARCHITECTURE.md` gana la sección «Restore»; `README.md` el ejemplo de uso. Esta parte también la lleva el paso 36.

## APIs used

| Símbolo | Firma | Archivo |
|---|---|---|
| `selfupdate.Status` | `struct{Version, Available string; Phase Phase; Message string}` (JSON `version`,`available`,`phase`,`message`) | `selfupdate/supervisor.go:44` |
| `selfupdate.PathStatus/PathCheck/PathApply` | `"/status"`, `"/check"`, `"/apply"` | `supervisor.go:30` |
| `selfupdate.SupervisorPort` | const `"8080"` | `selfupdate/layout.go:20` |
| `env.Get` | `func Get(key string) string` (resuelve también `<KEY>_FILE`, D22) | `webtyp.com/env` `env.go:8` |
| `crud.ApplyAndPublish()` | `() crud.RuleAnswer` | `webtyp.com/crud` |
| `model.AddMyBusinessRule` | valor de `model.Rules.<Op>` | `webtyp.com/model` |

Si una firma del tag publicado difiere de esta tabla, detente y anótalo en el master; nunca la adivines.

## Entrega

`gotest` verde en `selfupdate` y en `selfupdate/tests` (su `go.mod` aparte). Las dos partes van en el paso 36 (la Parte 2 primero: la necesita PR4). Sin permiso ni avances: al pasar, `Estado` del paso 36 = `✅ local · …`. Commit tras cada etapa; nunca `git reset/restore/checkout --/stash`; nunca escribas `go.sum`/`go.mod` a mano (`go get`, `go mod tidy`).
