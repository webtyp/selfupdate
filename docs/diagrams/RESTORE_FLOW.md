# Flujo de restauración (`selfupdate restore`)

```mermaid
flowchart TD
    A["Validar archivo en backups/<file>.sql"] -->|"inválido o fuera de backups/"| E1["ErrRestoreFileNotInBackups (400)"]
    A -->|"válido"| B["Tomar copia de seguridad actual (backup)"]
    B -->|"error"| E2["Abortar sin tocar la base"]
    B -->|"ok"| C["StopService(app)"]
    C --> D["RecreateEmptyDatabase()"]
    D --> F["LoadSQL(archivo) + LoadSQL(AppUserGrantsSQL)"]
    F --> G["Migrate(state.Image) + Switch(state.Image) + waitHealthy()"]
    G -->|"ok"| H["PhaseIdle (200)"]
    D & F & G -->|"fallo"| R["Un intento de rescate: RecreateEmptyDatabase + LoadSQL(backup) + grants + Migrate + Switch"]
    R --> E3["ErrRestoreFailed (errors.Join)"]
```
