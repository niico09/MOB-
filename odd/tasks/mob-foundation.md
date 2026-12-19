# MOB foundation
Objective: build the MOB runtime in Go (single language), starting with the bot tree model and context/skill resolution.
Branch: feat/mob-foundation · Delivery: ask-on-risk · Test runner: `go test ./...`

## Specs
- S1. Language: "no es GO y RUST. en realidad es Go o RUST, cualquiera de esos 2." → Go chosen.
- S2. LLM backends: "Usar CLI" → providers run the official CLIs (`claude`, `codex`, `opencode`) as subprocesses; no token extraction.
- S3. Bot tree: two families, `personales` and `trabajo`; every directory under a family is a bot node with optional `index.md` (context), skills and MCP connectors.
- S4. Skills: "cada bot puede definir sus propias skills locales y consumir skills compartidas." Local skills = `skills/<name>.md`, `skills/<name>/skill.md`, or a child dir containing `skill.md` (README example `ingresos/tracking/skill.md`). Shared skills = `<root>/shared/skills/`.
- S5. Global inheritance: "toggle/opción para incluir o excluir skills y preferencias globales definidas fuera del proyecto." Global dir = `$MOB_GLOBAL_DIR` or `~/.config/mob`. Toggle = `inherit_global` in `mob.toml` (nearest wins) and CLI `--no-global`. Assumption: default `true`.
- S6. Precedence (proposed by Claude, not yet challenged): skill name conflicts resolve nearest-first: node → ancestors → shared → global. Context is composed general→specific: global → family root → … → node.
- S7. MCP: "cada ámbito o bot puede declarar sus conectores MCP" via `[[mcp]]` in `mob.toml`; inherited down the tree, nearest wins by name.
- S8. CLI: `mob tree` lists bots; `mob resolve <bot> [--json] [--no-global]` prints the resolved context, skills and MCP.
- S9 (later). Provider adapters over CLIs + `mob chat <bot>`.
- S10 (later). Inter-bot bus, envelopes, `personales`↔`trabajo` deny-by-default, JSONL trace.
- S11 (later). `mob project add` (existing/greenfield) + 3-worker herdr/worktree template.
- S12 (later). TUI.

## Tasks
- T1 [S3-S8] inline — tree scanning + resolver + CLI — done, commit 5742a7c, PR #1 (RED bot pkg observed; 13 tests green; smoke OK)
- T2 [S2,S9] inline — providers over CLIs + chat — done (RED provider/chat/bot observed; 30 tests green; real claude smoke OK)
- T3 [S10] inline — bus — done (RED bot/bus observed; 44 tests green)
- T4 [S11] inline — work projects — done (RED project observed; all tests green; real git smoke OK; real herdr-flow arm NOT run)
- T5 [S12] inline — TUI — done (RED tui observed; 64 tests green; real pty smoke OK)

## Log
- L1 (2026-12-18) "analiza el README.md de este proyecto para debatir, armar un plan de ejecucion y llevarlo a cabo. Si o si quiero armarlo en GO y RUST"
- L2 (2026-12-18) "1. no es GO y RUST. en realidad es Go o RUST, cualquiera de esos 2. 2. Usar CLI" → Go chosen (process orchestration, MCP Go SDK, Bubbletea).
- L3 (2026-12-18) T1 done: internal/bot (Scan, Resolver), internal/cli (tree, resolve), README conventions. Next: T2 providers over CLIs.
- L4 (2026-12-18) "por cada T, crea el PR" → one PR per task, stacked to main (each T branches from the previous). T1 → PR #1 (~1030 authored lines, size:exception noted).
- L5 (2026-12-18) "segui haste el ultimo T sin mi permiso, te apruebo ahoa" → continue T2..T5 autonomously, one PR per T; design decisions recorded here as assumptions.
- L6 (2026-12-18) T2: provider registry over CLIs (claude via stdin + --append-system-prompt; codex/opencode with combined prompt), chat.Session with in-prompt history, cli.App with per-command flags. MCP is resolved but not yet passed to CLIs (assumption: deferred).
- L7 (2026-12-18) T3 assumptions: receiver-side allow_from (prefix or "*", accumulated along chain); envelopes logged to .mob/bus.jsonl including denied/failed; receiver answers through its own provider via chat session. Bots invoking `mob send` from inside an LLM turn is deferred.
- L8 (2026-12-18) T4 assumptions: herdr-flow is the real tool (~/.local/bin/herdr-flow); MOB never edits ~/.config/herdr/flow.json, it prints the repos entry; first worker role = herdr-flow worker, rest = gates; parallel worktrees use <branch>-<n>. Refactor: process package owns Command/Runner/ExecRunner.
- L9 (2026-12-18) T5: Bubbletea TUI (bubbletea v1.3.11, bubbles v1.0.1, lipgloss v1.1.1) behind a tui.Backend interface; arm always dry-runs first and needs y. Smoke finding: a fake pty that never answers the OSC background-color query delays the first frame ~5s; a hypothesis that explicit WithInput disabled raw mode was tested and refuted, change reverted.
