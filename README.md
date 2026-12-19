# MOB — My Own Bots

<p align="center"><img src="assets/mob-icon.svg" width="96" height="96" alt="Icono de MOB"></p>

> Plataforma local de bots estilo Grok Bot corriendo en tu propia PC, impulsada con tus credenciales de **OpenCode Go**, **Claude** y **GPT**.

## Visión

Centralizar tus asistentes personales y de trabajo en un entorno propio, basado en archivos, con contexto jerárquico, skills reutilizables, integraciones vía MCP y orquestación de desarrollo sobre `herdr-flow` y `git worktrees`.

## Principios clave

- **Ejecución local con tus credenciales:** corre en tu PC usando proveedores configurables (`OpenCode Go`, `Claude`, `GPT`).
- **Dos grandes familias:** separación clara entre `personales` y `trabajo`.
- **Skills propias y compartidas:** cada bot puede definir sus propias skills locales y consumir skills compartidas.
- **Herencia global opcional:** toggle/opción para incluir o excluir skills y preferencias globales definidas fuera del proyecto.
- **Comunicación entre bots:** cualquier bot puede comunicarse con cualquier otro bot.
- **Integraciones por MCP:** cada ámbito o bot puede declarar sus conectores MCP (por ejemplo, Google Calendar).

## Estructura de ejemplo

```text
MOB/
├── personales/
│   └── familia/
│       ├── index.md              # contexto compartido: integrantes, edades, etc.
│       ├── ingresos/
│       │   ├── tracking/
│       │   │   └── skill.md
│       │   └── ahorros/
│       │       └── excel
│       ├── estudios/
│       ├── objetivos/
│       └── [MCP: Google Calendar]
└── trabajo/
    ├── DUCE/
    │   ├── deploys/
    │   ├── evolutivos/
    │   ├── BE/
    │   │   └── skills/
    │   └── FE/
    │       └── skills/
    └── CLANK/                    # misma estructura que DUCE
```

## Flujo de proyectos de trabajo

### Alta de un proyecto nuevo
Al agregar un proyecto dentro de `/trabajo`, MOB pregunta si se trata de:
- **Proyecto existente** (importar repo/estructura actual), o
- **Greenfield** (crear desde cero).

### Setup por defecto de workers (`herdr-flow` + `worktrees`)
Para cada repo o módulo de código se sugiere por defecto un equipo de **3 workers** coordinados con `herdr-flow`, pudiendo levantar **uno o más worktrees en paralelo**:

```text
DUCE/
└── BE/
    └── herdr-flow (1 o más worktrees)
        ├── dev worker  → desarrollador
        ├── qa worker   → QA
        └── tst worker  → test
```

## Implementación (Go)

MOB está escrito en Go. Los LLM se usan a través de sus CLIs oficiales (`claude`, `codex`, `opencode`), cada una con su propia autenticación.

### Convenciones del árbol

| Elemento | Ubicación |
|---|---|
| Bot | cualquier carpeta bajo `personales/` o `trabajo/` |
| Contexto del bot | `<bot>/index.md` |
| Skills locales | `<bot>/skills/<nombre>.md`, `<bot>/skills/<nombre>/skill.md` o `<bot>/<nombre>/skill.md` |
| Skills compartidas | `shared/skills/` |
| Ámbito global | `$MOB_GLOBAL_DIR` o `~/.config/mob` (`index.md` + `skills/`) |
| Configuración | `mob.toml` en la raíz o en cualquier bot |

```toml
# mob.toml
inherit_global = false   # toggle de herencia global (por defecto: true)
provider = "codex"       # claude | codex | opencode (por defecto: claude)
model = "gpt-5"          # opcional; se pasa tal cual a la CLI

[[mcp]]
name = "gcal"
command = "gcal-mcp"
args = []
```

### Precedencia

- **Contexto:** se compone de lo general a lo específico: global → ancestros → bot.
- **`provider` / `model`:** flag de la CLI → `mob.toml` más cercano → raíz → `claude` por defecto.

### Interfaz de terminal

```bash
mob ui
```

- **Izquierda:** el árbol de bots. **Derecha:** proveedor, contexto, skills, MCP y, si es un proyecto, su **equipo**: `dev → worker`, `qa → gate`, `tst → gate`, con repo y rama base.
- `enter` abre el chat con el bot, `l` muestra su log de mensajes, `a` arma el equipo con herdr-flow (siempre muestra el plan en dry-run y pide `y` para confirmar), `q` sale.

### Interfaz web

```bash
mob web [--root dir] [--addr host:port]     # por defecto 127.0.0.1:7788
```

Sirve una consola local (bind a `127.0.0.1`) con HTML, CSS y JS embebidos en el binario (`internal/web/static`), sin CDN ni fuentes externas, y una API JSON sobre los mismos paquetes que usa la CLI:

- **Bots:** árbol colapsable de `personales/` y `trabajo/`; el detalle resuelve contexto por capas, skills con su origen, MCP, herencia global (con simulación de `--no-global`), `allow_from` y proveedor/modelo.
- **Chat:** conversación con el bot a través de su CLI (`claude`, `codex` u `opencode`); la sesión vive en memoria del servidor y el historial viaja en cada prompt.
- **Workers:** si el bot es un proyecto muestra su configuración (`kind`, repo, rama base, workers), la entrada para `herdr-flow` y ejecuta `arm` con cantidad de worktrees, rama y dry-run.
- **Mensajes entre bots:** lee `.mob/bus.jsonl`, agrupa por trace y envía mensajes entre bots (el receptor responde con su propio proveedor).
- **Alcance global:** `~/.config/mob` (`index.md` y skills), skills compartidas y proveedores disponibles en `PATH`.
- **Nuevo proyecto:** alta equivalente a `mob project add` (existente o greenfield, repo, flow key, rama base y workers).
- **Marca y carga:** favicon y marca de la barra lateral con `internal/web/static/mob-icon.svg`; los estados de carga usan `internal/web/static/mob-loading.svg` (animación de 3 s con fallback estático para `prefers-reduced-motion`). Los SVG originales y sus previews viven en `assets/`.

### Proyectos de trabajo

```bash
mob project add trabajo/DUCE/BE --existing ~/repos/Fixy-be          # importar un repo existente
mob project add trabajo/CLANK/API --greenfield ~/repos/clank-api    # crear desde cero (git init)
mob project list
mob project flow trabajo/DUCE/BE                                     # entrada para herdr-flow
mob project arm trabajo/DUCE/BE --worktrees 2 --branch feat/login --dry-run
```

- `add` crea el bot bajo `trabajo/` (no pisa un `index.md` existente) y agrega una sección `[project]` a su `mob.toml`: `kind`, `repo`, `flow_key` (por defecto, el nombre del repo), `base_branch` (`main`) y `workers` (`dev, qa, tst`).
- **Equipo de workers:** el primer rol es el `worker` desarrollador de herdr-flow; el resto son `gates`. Cada gate debe existir en `gate_profiles` de `~/.config/herdr/flow.json` (por ejemplo, `--workers dev,qa,review`).
- **MOB no edita `flow.json`:** `project flow` imprime la entrada para que la revises y la agregues (junto con su layout en `layouts.json`).
- `arm` ejecuta `herdr-flow arm` una vez por worktree; con `--worktrees N` cada uno usa su propia rama `<branch>-<n>`, porque git no permite la misma rama en dos worktrees.

### Mensajería entre bots

```bash
mob send trabajo/DUCE/BE trabajo/DUCE/FE "¿cuándo deployamos?" --intent ask --trace t-1
mob log --trace t-1          # o --bot <path>, --json
```

- Cada mensaje es un sobre `{id, trace_id, reply_to, from, to, intent, payload, status, error, time}` que se agrega a `.mob/bus.jsonl` (append-only), incluidos los denegados y fallidos.
- El bot destinatario responde con su propio contexto y proveedor.
- **Permisos:** dentro de una familia todo está permitido. Entre `personales` y `trabajo` se deniega por defecto; el **receptor** habilita remitentes en su `mob.toml` (las reglas se acumulan por la cadena de ancestros):

```toml
allow_from = ["personales/familia"]   # prefijo de path; "*" acepta cualquiera
```

### Chat

`mob chat` arma un system prompt con la identidad del bot, su contexto y el índice de skills, y ejecuta la CLI elegida con la raíz del proyecto como directorio de trabajo (así el modelo puede leer las skills). El historial de la conversación viaja dentro de cada prompt, por lo que funciona igual con cualquier CLI. Cada CLI usa su propia sesión/autenticación: MOB nunca lee ni guarda credenciales.
- **Skills y MCP con el mismo nombre:** gana el más cercano: bot → ancestros → compartidas → global.
- **`inherit_global`:** gana el `mob.toml` más cercano; `--no-global` lo desactiva siempre.

### Uso

```bash
go build -o mob ./cmd/mob
mob tree --root .                                   # lista los bots
mob resolve personales/familia/ingresos             # contexto, skills y MCP efectivos
mob resolve trabajo/DUCE/BE --json --no-global
mob chat personales/familia "¿qué tenemos esta semana?"   # una consulta
mob chat trabajo/DUCE/BE --provider codex                  # REPL (/exit o Ctrl-D para salir)
go test ./...
```

## Preguntas abiertas / Próximos pasos

- **Interfaces (UI):** `mob ui` (terminal) y `mob web` (consola local con arm de worktrees en paralelo desde el panel de workers) ya están implementadas, con icono, favicon y loader animado; pendiente: editar `mob.toml` desde la UI y listar worktrees existentes.
- **Protocolo de mensajería entre bots:** formato de mensajes, permisos entre familias (`personales` ↔ `trabajo`) y trazabilidad.
- **Resolución de contexto y skills:** orden de precedencia entre `index.md` locales, skills del proyecto y preferencias globales opcionales.
