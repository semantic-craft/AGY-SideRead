# AGY-SideRead

SideRead ships two MCP App plugins from one Go reader and one TypeScript UI.

- Keep Antigravity packaging in `plugins/agy/` and Codex packaging in `plugins/codex/`. Each host has its own manifest, skills and version.
- Keep shared runtime code in `cmd/agy-sideread/`, `internal/` and `ui/`. Edit the UI source and rebuild the embedded page with `./scripts/check`.
- Preserve the public install commands `./scripts/install` (AGY) and `./scripts/install-codex` (Codex). See [packaging](./plugins/README.md).

Run `./scripts/check` to verify changes.
