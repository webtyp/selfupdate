---
PLAN: "refactor(deps): isolate test module and drop all external dependencies from root go.mod"
EXECUTOR: jules
REVIEWER: none
---

> Read AGENTS.md at the repo root before any change.
> **Finish by yourself:** when the delivery check passes, commit, push and open the pull request. Never ask whether to
> proceed or finalize — nobody answers, and a session that waits ends without your work.
> Commit after every stage. Never run `git reset`, `git restore`, `git checkout -- <file>` or `git stash` on your own
> work. Never hand-edit `go.sum` or `go.mod` hashes — only `go get` and `go mod tidy` write them.

## Contexto y objetivo

Hoy `webtyp/selfupdate/go.mod` lista **107 dependencias indirectas** (**73 externas** ajenas a `webtyp.com/*`) a pesar de que el paquete raíz solo importa `webtyp.com/deploy`, `webtyp.com/lang`, `webtyp.com/update` y `webtyp.com/update/keyless`:

1. **68 externas** entraban por `webtyp.com/update/keyless` → `github.com/sigstore/sigstore-go` (se eliminan en el plan previo de `webtyp/update`).
2. **5 externas** (`imaging`, `nativewebp`, `tdewolff/parse/v2`, `x/image`, `x/tools`) más ~25 módulos de UI/build de `webtyp.com/*` (`sitec`, `dom`, `css`, `pwa`, `goesm`, `tinygo`, etc.) entran únicamente porque `tests/workflow_sync_test.go` importa `webtyp.com/gorelease` y `webtyp.com/ghaction` dentro del `go.mod` raíz en lugar de aislar `tests/` en su propio `tests/go.mod`.

Este plan:
1. Aísla la suite `tests/` en su propio módulo `tests/go.mod` (`module webtyp.com/selfupdate/tests`, `replace webtyp.com/selfupdate => ..`), dejando `webtyp.com/gorelease` y `webtyp.com/ghaction` fuera del módulo raíz.
2. Actualiza `webtyp.com/update` a la versión sin `sigstore-go` (en ejecución local usar `replace webtyp.com/update => ../update` hasta publicar `webtyp/update`).
3. Limpia `go.mod` y `go.sum` raíz para que `webtyp/selfupdate` quede con **0 dependencias externas** (solo `webtyp.com/deploy`, `webtyp.com/lang`, `webtyp.com/update` y sus indirectas de `webtyp.com/*`).
4. Actualiza la documentación (`docs/diagrams/PLACEMENT.md`, `docs/ARCHITECTURE.md`, `README.md`).

### Prerrequisito

El plan de `webtyp/update` (`docs/PLAN.md` en `webtyp/update`, que reemplaza `sigstore-go` en `webtyp.com/update/keyless` por el verificador puro de stdlib) debe haberse ejecutado primero.

- Si `webtyp/update` ya fue publicado, usar `go get webtyp.com/update@latest`.
- Si se verifica en local antes de publicar `webtyp/update`, agregar temporalmente `replace webtyp.com/update => ../update` en `go.mod` y en `tests/go.mod`.

### Anti-footguns

- `selfupdate` corre solo nativamente en Linux (ver `AGENTS.md` → «This repo»). La stdlib (`net/http`, `encoding/json`, `os`, `errors`, `strings`) es legítima aquí: **NO** reemplazarla por `webtyp/fmt` ni `webtyp/json`.
- No cambiar el contrato público de `selfupdate` ni `layout.go`.
- No borrar ni alterar ningún test existente en `tests/`; todos siguen ejecutándose bajo `tests/go.mod`.

## Tools

```bash
go install webtyp.com/devflow/cmd/gotest@latest
export PATH="$PATH:$(go env GOPATH)/bin"
```

---

## Stage 1: Aislar `tests/` en `tests/go.mod`

### 1.1 Crear `tests/go.mod`

Crear `tests/go.mod` con el módulo separado (patrón estándar del ecosistema, igual que `webtyp/definitionc/tests/go.mod`):

```go
// Separate test module: isolates release-workflow sync test deps (gorelease, ghaction)
// so the root webtyp.com/selfupdate module stays zero-external-dependency.
module webtyp.com/selfupdate/tests

go 1.27.4

replace webtyp.com/selfupdate => ..
```

### 1.2 Resolver dependencias en `tests/`

Ejecutar dentro de `tests/`:

```bash
cd tests && GOPRIVATE=webtyp.com/*,github.com/veltylabs/* GOFLAGS=-mod=mod go mod tidy
```

(Si `webtyp/update` aún no está publicado y se valida en local, agregar `replace webtyp.com/update => ../../update` a `tests/go.mod` antes de `go mod tidy`.)

Commit del stage 1.

---

## Stage 2: Limpiar `go.mod` raíz y verificar 0 dependencias externas

### 2.1 Actualizar `webtyp.com/update` y limpiar `go.mod` raíz

En la raíz de `webtyp/selfupdate`:

- Si `webtyp/update` ya fue publicado:
  ```bash
  GOPRIVATE=webtyp.com/*,github.com/veltylabs/* GOFLAGS=-mod=mod go get webtyp.com/update@latest
  ```
- Si se valida en local antes de publicar `webtyp/update`:
  ```bash
  go mod edit -replace webtyp.com/update=../update
  ```

Luego ejecutar en la raíz:

```bash
GOPRIVATE=webtyp.com/*,github.com/veltylabs/* GOFLAGS=-mod=mod go mod tidy
```

### 2.2 Verificación obligatoria de borrado en `go.mod` raíz

Confirmar que en `go.mod` raíz:
- No aparecen `webtyp.com/gorelease`, `webtyp.com/ghaction`, `webtyp.com/sitec` ni `webtyp.com/crypto` como `require` directo de tests:
  - `grep -E 'webtyp\.com/(gorelease|ghaction|sitec)' go.mod` → vacío.
- No aparece **ninguna** dependencia externa fuera de `webtyp.com/*`:
  - `grep -E '^\t(github\.com|go\.|golang\.org|google\.golang\.org|k8s\.io|filippo\.io)/' go.mod` → vacío.

Ejecutar `gotest` en la raíz (ejecuta tanto el módulo raíz como `tests/`) y confirmar que todos los tests pasan en verde.

Commit del stage 2.

---

## Stage 3: Documentación (`docs/diagrams/PLACEMENT.md`, `docs/ARCHITECTURE.md`, `README.md`)

Toda la documentación de `webtyp/selfupdate` va en **inglés**.

1. **`docs/diagrams/PLACEMENT.md`:** crear el diagrama de ubicación (`flowchart TD` sin `subgraph`, con contexto y recorrido numerado) basado en `go.mod` real:
   - Qué importa el módulo raíz `webtyp.com/selfupdate`: `webtyp.com/deploy`, `webtyp.com/lang`, `webtyp.com/update`, `webtyp.com/update/keyless` (0 dependencias externas).
   - Qué importa solo `tests/go.mod`: `webtyp.com/gorelease`, `webtyp.com/ghaction`, `webtyp.com/crypto`.
   - Quién importa `webtyp.com/selfupdate`: `webtyp/app`, `webtyp/gorelease`.
2. **`docs/ARCHITECTURE.md`:** en la sección `2.1 Files in This Repository`, agregar una fila para `tests/go.mod` explicando que aísla las dependencias de verificación del workflow de release (`gorelease`, `ghaction`) para mantener el módulo raíz libre de dependencias externas y de build/UI; y enlazar `docs/diagrams/PLACEMENT.md`.
3. **`README.md`:** agregar `docs/diagrams/PLACEMENT.md` en la tabla `## Documentation Map` (manteniendo el `README.md` en ≤ 150 líneas y las 4 secciones intactas).

Commit del stage 3.

---

## Stages

| Stage | Goal | Files |
|---|---|---|
| 1 | Aislar la suite de tests en su propio módulo `tests/go.mod` | `tests/go.mod`, `tests/go.sum` |
| 2 | Actualizar `webtyp.com/update`, limpiar `go.mod` raíz y verificar 0 dependencias externas | `go.mod`, `go.sum` |
| 3 | Agregar diagrama de ubicación y actualizar documentación | `docs/diagrams/PLACEMENT.md`, `docs/ARCHITECTURE.md`, `README.md` |

## Delivery check

```bash
GOPRIVATE=webtyp.com/*,github.com/veltylabs/* GOFLAGS=-mod=mod gotest
! grep -E 'webtyp\.com/(gorelease|ghaction|sitec)' go.mod
! grep -E '^\t(github\.com|go\.|golang\.org|google\.golang\.org|k8s\.io|filippo\.io)/' go.mod
```

Un PR que no compile, o cuyas pruebas no hayan podido ejecutarse, es una entrega fallida.
