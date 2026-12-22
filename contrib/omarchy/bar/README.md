# Extras de la barra de Omarchy

Widgets propios para la barra de Omarchy (Quickshell) y colectores para su panel de agentes.
Todo vive en la configuración del usuario: no se toca `/usr/share/omarchy`, así que sobrevive a
`omarchy update`.

```bash
contrib/omarchy/bar/install.sh            # instala o actualiza (idempotente)
contrib/omarchy/bar/install.sh --host     # + ajustes de este equipo (WirePlumber, Ollama 32k; pide sudo)
contrib/omarchy/bar/install.sh --remove   # quita los widgets y colectores
```

## Widgets

| Plugin | Ícono | Clics | Qué muestra |
|---|---|---|---|
| `juansebas7ian.spotify` | Spotify | izq. panel · central pausa · der. siguiente · rueda | **Independiente de la app de Spotify.** Controles por MPRIS de spotifyd (dispositivo "Omarchy"); todo lo demás con el backend en Go `omarchy-spotify` (API web con el token de tu propia app, renovado por él mismo; adaptado a la API de febrero de 2026: `/playlists/{id}/items`, `/me/library`, búsqueda de 10). Pestañas Recent · Playlists · Albums · Liked · Top · **Search**; clic en una lista o álbum = sus canciones; en cada canción: reproducir dentro de la lista, poner en cola, me gusta, añadir a una lista (o crear una), quitar de una lista propia. Reproducir se verifica (debe sonar en este PC); si spotifyd se queda sin la clave de audio ("Audio key response timeout"), `omarchy-spotify-heal.service` limpia la caché corrupta, reinicia spotifyd y retoma en el mismo segundo (máx. 3 veces cada 10 min). Pruebas: `cd contrib/omarchy/go && go test ./...` |
| `juansebas7ian.cloud` | 󰅟 (↑N = archivos por subir en total; rojo = un servicio falló o la sesión de Apple caduca en ≤ 3 días) | izq. panel · der. abrir `~/GoogleDrive` | **Pestañas** Resumen (avisos y una tarjeta por servicio) · **Drive** (interruptor de montaje, espacio Drive · Gmail/Fotos · papelera, caché, transferencias y cola de subida, recientes) · **iCloud** (conectar y renovar la sesión de 30 días, montaje, documentos con su estado ☁ ◐ ✓ ⏳ ↑ y descarga, iCloud Fotos, recientes) · **Photos** (Google Fotos: pausa, progreso, orígenes con interruptor, subidas recientes) · **Dropbox** (pausa, espacio, recientes; sustituye a `omarchy.dropbox`). `omarchy-cloud status` (Go, `go/cmd/omarchy-cloud`) consulta los cuatro en un proceso; las acciones van a `omarchy-cloud gdrive|icloud …`, `gphotos-sync` y `dropbox-cli` |
| `juansebas7ian.ollama` ("Local AI") | 󰧑 (% mientras descarga) | izq. panel · der. chat de llama.cpp en el navegador | **llama.cpp es el backend por defecto de los agentes**: `llama-router.service` (llama-server en modo router, sin GPU en reposo) carga el modelo que pide el agente y lo descarga tras 15 min sin uso. Pestañas **llama.cpp** (modelos de Hugging Face y de Ollama con arquitectura, cuantización, tamaño y si caben en la GPU; cargar/descargar, modelo por defecto ★, borrar, aplicar cambios) · **Ollama** (modelos, liberar memoria, chat en terminal, buscar y descargar de ollama.com; el nombre se valida antes: antes un texto con espacios daba un "HTTP 400" sin explicación) · **Hugging Face** (buscar GGUF, ver las cuantizaciones reales del repositorio con su tamaño y si caben en la RTX, descarga reanudable a `~/ai/models/gguf`, proyector de visión opcional) · **Settings** (backend, contexto, capas GPU, flash attention, caché KV, hilos, lotes, plantillas jinja, líneas extra, inactividad, modelos a la vez, puerto). Backend en Go `omarchy-llm` (`status`, `sync`, `up`, `load`, `unload`, `set`, `backend`, `hf-search`, `hf-files`, `hf-pull`, `ollama-pull`…): genera `~/.config/omarchy-llm/models.ini`, el proveedor `llama` de opencode y `llama-local` de Pi. `oc-run` abre opencode con el backend elegido |
| `juansebas7ian.hardware` | 󰔏 + temperatura de la CPU (rojo con cualquier alerta; N = actualizaciones de drivers + BIOS) | izq. panel · der. btop | **Pestañas** Summary (alertas y tarjetas: CPU, GPU, RAM, bomba, disco, drivers, Bluetooth, baterías) · **CPU** (gráficas de 2 min de temperatura, carga y enfriador; hilos; memoria; bomba y ventiladores con su papel; todas las temperaturas; disco y red) · **GPU** (NVML en vivo, procesos, Radeon, driver, DKMS por kernel, GSP, CUDA probado con `libcuda`, cuDNN) · **Disks** (discos y salud NVMe, qué ocupa con navegación por carpetas, Steam por juego, firmware y TBW, disponible, qué liberar) · **Drivers** (BIOS frente a ASUS, `omarchy-hwcheck`, actualizaciones, drivers cargados) · **Devices** (Bluetooth con batería, conectar, reconexión al arrancar por dispositivo, visibilidad; baterías Logitech por solaar; teclados, ratones y mandos con `pad-keepalive`; audio; cámaras; árbol USB con los errores del arranque). Teclas: h/l o 1-6 pestañas, j/k desplazar, r revisar, b btop |
| `juansebas7ian.vpn` | 󰕥 + código del país conectado / 󰒙 apagado (rojo si IPv6 se escapa del túnel) | izq. panel · der. conectar la última ubicación / desconectar | **Pantallas** (flecha atrás o Esc): **Home** (tarjeta con bandera, ciudad, país, proveedor y estado; botón grande Conectar/Desconectar; selector de ubicación; qué ven los sitios: IP, ciudad, red, IPv6) · **Locations** (Surfshark / Proton Free; buscar país o ciudad; filtro por región; recientes; todas las ubicaciones agrupadas por región con bandera y carga del servidor; un clic conecta) · **Details** (protocolo, servidor, endpoint, interfaz, IP del túnel, DNS, tráfico, tiempo conectado, región y carga, IP pública y fuga IPv6) · **Accounts** (clave de Surfshark, servidores de Proton con borrar, importar de `~/Downloads`, enlaces y apps oficiales). **Surfshark: la clave se crea en el PC** (`omarchy-vpn surfshark-keygen`, botón "Create the key on this PC": `wg genkey`, la privada nunca sale del equipo; la pública se copia y se pega en my.surfshark.com → Manual setup → WireGuard → "I have a key pair", como en la guía oficial de macOS) **o se toma de un `.conf` descargado; una sola clave sirve para las 142 ubicaciones** de su API pública (`api.surfshark.com/v3/server/clusters/generic`, caché 6 h): se importa un `.conf` cualquiera, se guarda la clave en `~/.config/omarchy-vpn/surfshark.json` (0600) y al elegir ubicación se reescribe el perfil `Surfshark` (`ss-wg`). Proton Free: un perfil por `.conf` importado. Al conectar se exige respuesta del servidor (bytes recibidos por el túnel tras una consulta DNS, máx. 8 s); si no, se baja el túnel para no dejar el PC sin internet (p. ej. clave aún no registrada). Prueba de fugas IP + DNS (bash.ws) en Details, comparando con el ISP visto sin VPN (`~/.local/state/omarchy-vpn/home.json`). Backend `~/.local/bin/omarchy-vpn` (Go, `go/cmd/omarchy-vpn`: `status`, `locations`, `connect`, `down`, `toggle`, `import`, `delete`, `forget-surfshark`, `surfshark-keygen`, `leaktest`). Perfiles sin autoconexión, DNS exclusivo del túnel (`dns-priority -50`, `~.`) e IPv6 al túnel si el proveedor no tiene (`fd00:5f5f:5f5f::2/128` + `::/0`). Teclas: c conectar/desconectar, l ubicaciones (allí, escribir = buscar; Enter conecta la primera), i detalles, a cuentas, r revisar |
| `juansebas7ian.clock` (clon de `omarchy.clock`, ocupa su lugar en el centro con el mismo formato) | la hora, como el reloj de Omarchy | izq. calendario · der. formato · medio zona horaria | El calendario de Omarchy + **Google Calendar**: puntos de colores (color de cada calendario) en los días con eventos; clic en un día = sus eventos debajo (hora, título, lugar, Meet); doble clic = nuevo evento ese día. **Pantallas** (← o Esc): **Agenda** (30 días, ampliable a 3 meses o un año), **New event** (título, fecha con Hoy/Mañana, todo el día o desde/hasta, calendario editable, recordatorio, lugar, notas; Enter guarda), **Event** (detalles, unirse a Meet, abrir el lugar en Maps, abrir en Google Calendar, **borrar** con confirmación; en eventos repetidos: solo este o toda la serie). Backend `~/.local/bin/omarchy-gcal` (Calendar API v3 con la biblioteca estándar de Python: `setup`, `status`, `sync`, `events`, `add`, `delete`, `tick`, `logout`): cliente OAuth propio en `~/.config/omarchy-google/client.json` (sirve también para Google Fotos), token en `~/.config/omarchy-gcal/`, caché de 2 meses atrás a 12 adelante en `~/.cache/omarchy-gcal/`. `omarchy-gcal.timer` (cada minuto): sincroniza cada 5 min y lanza **avisos de escritorio** con los recordatorios emergentes de cada evento. Teclas: n nuevo, a agenda, r sincronizar, t hoy, [ ] mes. Volver al reloj original: `omarchy plugin disable juansebas7ian.clock` |

Cada widget es un plugin con `manifest.json`, un `Panel.qml` y un backend que imprime JSON (se puede probar
solo, p. ej. `omarchy-llm status`). Los backends nuevos están en Go (`contrib/omarchy/go`, un binario por
widget, `go test ./...`); `install.sh` los prueba y compila.

### Hardware y Nube: estructura

```
plugins/juansebas7ian.hardware/
  Panel.qml            ícono, estado, pestañas, teclado; habla con el backend por stdin/stdout
  tabs/*Tab.qml        una pestaña por archivo, cargada solo al abrirla (recibe el panel como `hw`)
  backend (Go)         `omarchy-hardwared` (`go/cmd/omarchy-hardwared`, `go/internal/hw`): un único proceso
                       para todo: sensores cada 1 s (los emite cada 1 s solo con una pestaña en vivo abierta,
                       si no cada 5 s), NVML por dlopen; du, checkupdates y solaar en segundo plano y solo para
                       la pestaña abierta; CUDA en un proceso corto (`omarchy-hardwared cuda-probe`); alertas
                       en un solo sitio. `omarchy-hardwared --once live|drivers|storage|peripherals`
plugins/juansebas7ian.cloud/
  Panel.qml, tabs/*Tab.qml (recibe el panel como `cloud`), backend en Go: `omarchy-cloud`
shared/ui/             componentes comunes (Theme, Section, Pair, Gauge, Graph, Tile, TabBar, FileRow…)
sync-ui.sh             copia shared/ui a cada plugin con `.uses-shared-ui` (Omarchy no admite enlaces
                       simbólicos en un plugin); una prueba falla si alguna copia difiere
```

Umbrales de las alertas de Hardware (opcional) en `~/.config/omarchy-hardware/config.json`:
`{"cpuWarn": 85, "cpuCrit": 90, "gpuWarn": 83, "pumpMinRpm": 500, "ramWarn": 0.9, "diskFreeWarn": 0.1,
"batteryWarn": 15, "notify": true}`. Notifica las críticas (bomba parada, CPU ≥ cpuCrit, SMART) y las
baterías bajas una sola vez hasta que se resuelven; las actualizaciones de NVIDIA/CUDA/kernel, una vez por versión.
Nombres y papeles de los ventiladores: `~/.config/omarchy-sysmon/fans.json` (ruta de antes, por compatibilidad).

Pruebas: `cd contrib/omarchy/go && go test ./...` (backends en Go) y `cd contrib/omarchy/bar && python3 -m unittest tests.test_shared_ui tests.test_memguard_widget` (copias de `shared/ui`, widget de memguard).
Capturas sin ratón: `omarchy-shell juansebas7ian.hardware tab cpu` (o `juansebas7ian.cloud tab icloud`) y `grim`.

Reemplazan (2026-10-07) a `gdrive`, `icloud`, `gphotos`, `sysmon`, `cooling`, `storage`, `nvidia`, `drivers` y
`omarchy.dropbox`: `install.sh` los retira con respaldo en `~/.local/state/omarchy-bar-extras/backups/<fecha>/`.

## Colectores del panel de agentes

`omarchy.agents` (el ícono de Claude) muestra una pestaña por cada JSON en
`~/.local/state/omarchy/agents/usage/`. `bin/omarchy-agent-usage-antigravity` (tokens de las conversaciones
de Antigravity e IDE; cuota por modelo del servidor local mientras Antigravity está abierto) y
`bin/omarchy-agent-usage-opencode` (tokens por modelo; los locales marcados `· local`; VRAM y modelos de
Ollama como topes) los escribe `omarchy-agent-usage-extra` cada 2 min (`omarchy-agent-usage-extra.timer`).

## opencode: los modelos de Ollama, siempre al día

`bin/opencode-ollama-sync` escribe en `~/.config/opencode/opencode.json` (bloque `provider.ollama.models`) los
modelos que Ollama tiene de verdad: lee `/api/tags` y `/api/show`, omite los de solo embeddings, pone
`tool_call`, `reasoning`, visión y `limit` (contexto = mínimo entre el modelo y `OLLAMA_CONTEXT_LENGTH` del
servicio, salida = un cuarto, máx. 8192). Conserva los nombres que les pongas y cualquier otra clave; quita los
modelos borrados; con Ollama apagado no toca nada; respaldo diario `opencode.json.bak.<fecha>`.
`opencode-ollama-sync.path` lo ejecuta al descargar o borrar un modelo (vigila `/var/lib/ollama/blobs` y los
manifiestos) y `opencode-ollama-sync.timer` al iniciar sesión. `--dry-run` muestra el cambio.
Pruebas: `python3 -m unittest tests.test_opencode_sync`.

## Sesión: abrir lo mismo que había al apagar

`go/cmd/omarchy-session` + `systemd/omarchy-session.service`: guarda en cada cambio (eventos de Hyprland, con 3 s de
espera) en `~/.local/state/omarchy-session/session.json` y al iniciar sesión lo reabre, una vez por sesión de Hyprland:

- **Chrome/Chromium:** cada ventana con sus pestañas y la pestaña activa (se leen de `<perfil>/Sessions/Session_*`);
  las apps web instaladas vuelven a la página donde estaban (`Apps_*`). No vuelven el historial, el scroll, las
  pestañas fijadas ni los grupos.
- **Terminales:** su carpeta, con `btop`, `nvim`… si estaban delante, y Claude Code con `claude --resume <id>`.
- El resto por su `.desktop` o su línea de comandos.
- **Disposición:** se abre una ventana cada vez (así se sabe cuál es cuál), se reconstruye el árbol del mosaico
  `dwindle` con sus proporciones, y se reponen flotantes, pantalla completa, fijadas, escritorios especiales y foco.

Antes de restaurar se copia la sesión a `boot-<fecha>.json` (las 10 últimas); lo que no abra queda en el journal y se
puede repetir con `omarchy-session restore --from <archivo>`. Un cierre masivo (logout, apagado) congela el guardado
30 s. `omarchy-session show` muestra qué se abriría; `~/.config/omarchy-session/config.json` admite `enabled`,
`restore`, `exclude` (clases) y `rerun`. Pruebas: `go test ./internal/session`; de punta a punta, en un Hyprland
anidado con `OMARCHY_SESSION_NO_UWSM=1`.

## Bluetooth: teclados que piden código

`bin/bt-pair-keyboard ["Wave Keys"]` empareja teclados BLE de Logitech (Wave Keys, MX Keys, K380…) que solo
terminan si escribes en ellos un código de 6 dígitos: lo muestra en grande, y luego marca el teclado como de confianza y lo conecta.

## Servicios

- `rclone-gdrive.service`: monta el remoto `rclone:` en `~/GoogleDrive` con caché VFS completa y un socket
  de control privado (`$XDG_RUNTIME_DIR/rclone-gdrive.sock`) que lee el widget. Otro nombre de remoto:
  `RCLONE_REMOTE=midrive: install.sh`.
- `rclone-icloud.service`: monta el remoto `icloud:` (tipo `iclouddrive`, rclone ≥ 1.69) en `~/iCloud`, caché VFS completa
  (máx. 20 GB, 7 días) y socket `$XDG_RUNTIME_DIR/rclone-icloud.sock`. iCloud no avisa de cambios: las carpetas se releen cada 5 min.
  `rclone-icloud-photos.service` (opcional, desde el panel o `icloud-setup photos`): iCloud Fotos **solo lectura** en `~/iCloudPhotos`.
  Se instalan siempre; el montaje se activa cuando existe el remoto. Limitaciones de Apple: contraseña normal (no las de app),
  "Acceder a los datos de iCloud en la web" activado en el iPhone, y la sesión caduca a los 30 días (`icloud-setup reconnect`;
  la fecha queda en `~/.local/state/omarchy-icloud/authenticated`). Con Protección de datos avanzada, `Missing X-APPLE-WEBAUTH-TOKEN cookie`
  suele ser que hay condiciones de iCloud sin aceptar: entrar en icloud.com, aceptarlas y `icloud-setup reconnect` (rclone #9658/#9919).
  Tras 3 fallos en 15 min el montaje deja de reintentar (no insiste ante Apple). Pruebas: `python3 -m unittest tests.test_icloud`.
- `gphotos-sync.{service,timer,path}` + `~/.local/bin/gphotos-sync`: sube a Google Fotos (remoto `gphotos:`, tipo `googlephotos`)
  `~/GoogleFotos` (subcarpeta = álbum), las capturas (`~/Pictures`, sin subcarpetas → "Capturas de pantalla"), `~/Dropbox/Cargas de cámara`
  ("Cámara <año>") y las fotos y videos de Google Drive (`rclone:`, "Drive · <carpeta>", sin `Backups/`). Cada 30 min, 10 min tras
  arrancar y al momento cuando cambia `~/GoogleFotos` o `~/Pictures`. **Solo sube**: desde el 2025-03-31 la API de Google Fotos no deja
  leer la biblioteca salvo lo que subió la propia app, así que lo subido se anota en `~/.local/state/gphotos-sync/uploaded.jsonl`
  y nunca se vuelve a enviar (borrar una línea = volver a subir ese archivo). Ancho de banda limitado a 2,5 MB/s de 08:00 a 23:30
  (`bwlimit` en `~/.config/gphotos-sync/config.json`, junto con los orígenes y su álbum). Si Google corta por cuota diaria, el estado
  pasa a `quota` y la siguiente pasada sigue. `gphotos-sync plan` muestra qué falta por álbum. Requiere **client ID propio**
  (el compartido de rclone se retira en 2026): `gphotos-setup` guía su creación (proyecto, API Photos Library, pantalla de
  consentimiento **publicada** — en "Prueba" el permiso caduca a los 7 días —, cliente de escritorio). Pruebas:
  `python3 -m unittest tests.test_gphotos` (remotos `alias` de rclone hacia carpetas temporales, sin Google).
- `spotifyd.service` (del paquete `spotifyd`): reproductor de Spotify Connect, configurado en
  `~/.config/spotifyd/spotifyd.conf`.

## Pasos manuales (una vez)

1. Spotify en este PC (Premium): `omarchy pkg add spotifyd spotify-player`, `spotifyd authenticate` y
   `systemctl --user enable --now spotifyd`.
2. Listas en el panel: `spotify-bar-setup` (o "Connect" en el panel): abre el panel de desarrollador de Spotify,
   explica qué poner (Redirect URI `http://127.0.0.1:8989/login`, Web API), guarda tu Client ID en
   `~/.config/spotify-player/app.toml` y autoriza `spotify-player`.

## Notas

- Tras editar un `Panel.qml`, reinicia la barra (`omarchy restart shell`): la recarga en caliente deja viva la
  instancia anterior y la IPC sigue apuntando a ella.
- Los respaldos van a `~/.local/state/omarchy-bar-extras/backups/<fecha>/`, nunca junto a los plugins.
