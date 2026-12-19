# MOB web UI — API contract (frozen for T1/T2)

Server: `mob web [--root dir] [--addr 127.0.0.1:7788]` (default addr `127.0.0.1:7788`, local only).
Static: `GET /` → `internal/web/static/index.html`; `GET /static/<file>` → embedded `internal/web/static/*`.
All API responses are `application/json; charset=utf-8`. Errors: `{"error":"message"}` with 400/404/405/500/502.
Request bodies: JSON, max 1 MiB. Bot paths are repo-relative slash paths (`personales/familia`, `trabajo/DUCE/BE`).

## GET /api/overview
```json
{
  "root": "/abs/project/root",
  "globalDir": "/home/<user>/.config/mob",
  "globalExists": true,
  "globalIndex": "# Alcance global\n...",
  "globalSkills": [{"name":"resumen","path":"skills/resumen.md","source":"global"}],
  "sharedSkills": [{"name":"excel","path":"shared/skills/excel.md","source":"shared"}],
  "providers": ["claude","codex","opencode"],
  "providersAvailable": {"claude":true,"codex":true,"opencode":false},
  "bots": [{"path":"personales/familia","family":"personales","name":"familia"}],
  "projects": [{"bot":"trabajo/DUCE/BE","kind":"existing","repo":"/abs/repo","flow_key":"duce-be","base_branch":"main","workers":["dev","qa","tst"]}],
  "messages": [/* bus.Envelope objects, oldest first */]
}
```
- `bots` flattened in tree scan order (every node; frontend builds the tree from paths).
- `globalDir` is `$MOB_GLOBAL_DIR` or `os.UserConfigDir()/mob`; `globalExists` false when the dir is missing.
- `providersAvailable` via `exec.LookPath` (injectable in tests).
- `messages` = full `.mob/bus.jsonl` read (`bus.NewJSONLLog(logPath).Read(bus.Filter{})`), empty array when no file.

## GET /api/bot?path=<bot>[&noGlobal=1]
```json
{
  "resolution": { /* bot.Resolution JSON: bot,family,inherit_global,provider,model,allow_from,context[{source,content}],skills[{name,path,source,owner}],mcp[{name,command,args,env}] */ },
  "project": null
}
```
`project` (only for project bots):
```json
{
  "bot":"trabajo/DUCE/BE","kind":"existing","repo":"/abs/repo","flow_key":"duce-be","base_branch":"main","workers":["dev","qa","tst"],
  "flow": { /* project.FlowEntry(p) JSON: workspace,path,layout,worker,gates,base_branch */ }
}
```
- `noGlobal=1` → resolve with `bot.Options{DisableGlobal:true}` (read-only simulation of `--no-global`).
- Unknown bot → 404 `bot not found`.

## POST /api/chat
Request:
```json
{"bot":"personales/familia","message":"hola","provider":"","model":"","noGlobal":false}
```
Response `{"reply":"..."}`.
- Server keeps one `chat.Session` per (bot, provider, model, noGlobal) for the life of the process and reuses it so history persists; a failed turn does not enter history.
- Provider/model resolution: non-empty request value → bot resolution `provider`/`model` → `provider.Default`; Dir = abs project root.
- Unknown bot → 404; bad body → 400; provider error → 502 `{"error":"..."}`. Request context timeout is the caller's concern (no artificial short timeout).

## POST /api/chat/reset
Request `{"bot":"...","provider":"","model":"","noGlobal":false}` → `{"ok":true}`; drops the stored session.

## POST /api/arm
Request:
```json
{"bot":"trabajo/DUCE/BE","worktrees":1,"branch":"","dryRun":true}
```
Response:
```json
{"commands":["herdr-flow arm ..."],"output":"$ herdr-flow arm ...\n...","error":""}
```
- Uses `project.ArmCommands(p, project.ArmOptions{Worktrees,Branch,DryRun})` and runs them through the app Runner, concatenating output exactly like `mob project arm` (stops at first failure; failure text goes in `error` and HTTP 200 with the partial output).
- Validation errors from ArmCommands (e.g. `parallel worktrees need --branch`) → 400 `{"error":"..."}`.
- Non-project bot → 404/400 `bot is not a project`.

## POST /api/projects
Request:
```json
{"bot":"trabajo/ATLAS/BE","kind":"existing","repo":"~/repos/atlas-be","flowKey":"","baseBranch":"","workers":["dev","qa","tst"]}
```
Response 201: `{"project":{"bot":"...","kind":"...","repo":"/abs/...","flow_key":"...","base_branch":"main","workers":[...]}}`.
- `kind` must be `existing` or `greenfield`; repo expands a leading `~/` to `$HOME` then `filepath.Abs`.
- Calls `project.NewService(root, project.GitCLI{Runner}).Add(ctx, project.AddRequest{...})`; maps project errors (already exists / not under trabajo / bad key) to 400 `{"error":"..."}`.

## GET /api/messages[?bot=<path>][&trace=<id>]
Response `{"messages": [ /* bus.Envelope: id,trace_id,reply_to,from,to,intent,payload,status,error,time */ ]}` (oldest first; empty array when no log).

## POST /api/messages
Request:
```json
{"from":"personales/familia/ingresos","to":"trabajo/DUCE/BE","message":"...","intent":"ask","trace":""}
```
Response 200:
```json
{"envelope": { /* echoed reply envelope (status reply|denied|failed) */ }, "messages": [ /* all envelopes of that trace_id in log order */ ]}
```
- Runs `bus.Send` through `bus.New(bus.Deps{Directory, Deliverer (receiver answers via its provider CLI, same as cli chatDeliverer), Log: JSONLLog(logPath)})`.
- `intent` defaults to `ask`. Unknown from/to bot → 404 `bot not found` (before sending).
- Denied/failed sends still return 200 with the logged envelope(s) so the UI can show the status from the log.

## Static frontend (T2) contract
- Files in `internal/web/static/`: `index.html` (entry), `app.css`, `app.js`. `index.html` links `/static/app.css` and `/static/app.js`.
- No external URLs/CDNs/fonts. No mock data arrays in shipped JS: every view renders from the API above.
- Chat: provider select options come from `overview.providers`; model select free text/empty mapped to `model:""`.
- Workers tab shown only when `project` is non-null; it shows the real project config + `flow` entry (worker + gates) and the arm form (worktrees number, branch, dry-run checkbox, run → `POST /api/arm`, commands + output panel). No fake worktree rows.
- New project modal posts `POST /api/projects` with existing/greenfield, bot path under `trabajo/`, repo path, optional flow key, base branch, workers list; preview shows the `mob project add` equivalent and created structure (index.md, mob.toml [project], skills/).
- Resolver noGlobal checkbox re-fetches `GET /api/bot?path=…&noGlobal=1`.
- Mensajes: threads grouped from envelope trace_id (fallback id); diagram lanes = bot paths in personales/trabajo (from overview.bots); send form posts `POST /api/messages`.
- Alcance global: overview.globalDir/globalExists/globalIndex/globalSkills/sharedSkills + providers + CLI equivalents.
