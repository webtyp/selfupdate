# Actualizaciones de la aplicación (`selfupdate/updates`)

```mermaid
flowchart TD
    S["Lectura de estado (SoftwareUpdate.Read)"] -->|"GET /status ok"| S1["Devuelve version, available, phase, message"]
    S -->|"supervisor caído"| E1["ErrUpdateServiceDown"]

    C["Buscar ahora (SoftwareUpdateCheck.Create)"] -->|"POST /check"| C1{"¿Hay versión disponible?"}
    C1 -->|"no"| C2["phase: idle (sin pendiente)"]
    C1 -->|"sí"| C3["phase: available"]
    C -->|"supervisor caído"| E1

    T["Tarea periódica (*/5 * * * *)"] -->|"CheckForUpdate + UpdateStatus"| T1{"¿WaitingVersion != ''?"}
    T1 -->|"no"| T2["Nada que aplicar"]
    T1 -->|"sí"| T3{"¿signedInBrowserCount() == 0?"}
    T3 -->|"sí (nadie conectado)"| A["ApplyUpdate() (POST /apply)"]
    T3 -->|"no (alguien conectado)"| W["Espera; queda disponible para el botón"]

    B["Botón Aplicar (SoftwareUpdateApply.Create)"] -->|"con alguien conectado"| A
    A -->|"sin versión pendiente (409)"| E2["ErrNothingPending"]
    A -->|"supervisor caído"| E1
```
