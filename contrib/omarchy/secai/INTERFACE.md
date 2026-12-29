# Interfaz del agente de seguridad (schema 1)

Para conectarlo desde otra parte del proyecto. Todo es local; ninguna orden pide root.

| Orden | Salida |
|---|---|
| `omarchy-secai json [--refresh]` | un objeto: `schema`, `ok`, `report{at,verdict,findings[],checked,partial}`, `accounts[]`, `sources[]`, `intelAt`, `model`, `suggestions[]` |
| `omarchy-secai ask --json "…"` | `{ok, reply}` o `{ok:false, error}` |
| `omarchy-secai accept\|unaccept <key>` | aceptar o volver a mostrar un riesgo |
| `omarchy-secai accounts done\|undo <id>` | marcar una cuenta como revisada |
| `omarchy-secai fix <key>` | ejecuta la acción del hallazgo (`action.kind`: chmod, move, group, update, check, chrome); solo a pedido de una persona |
| `omarchy-secai undo <key>` | revierte chmod, move o group (lista en `done[]` de `json`) |
| `omarchy-secwatch once` | descargar listas, cruzar y revisar |

Cada hallazgo: `key` (estable), `level` (critical, high, medium, low, info), `area`, `title`, `evidence`, `fix`,
`url`, `path`, `accepted`, `action{kind,label,preview}`, `guide[]`. Archivos en `~/.local/state/omarchy-agents/security/`: `report.json`, `threats.json`
(escrito por el servicio en Rust). Reparto: Rust descarga y cruza; Go analiza y habla con el modelo por Pi.
