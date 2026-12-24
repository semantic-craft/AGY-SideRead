# AGY-SideRead

SideRead ships two MCP App plugins from one Go reader and one TypeScript UI.

- Keep Antigravity packaging in `plugins/agy/` and Codex packaging in `plugins/codex/`. Each host has its own manifest, skills and version.
- Keep shared runtime code in `cmd/agy-sideread/`, `internal/` and `ui/`. Edit the UI source and rebuild the embedded page with `./scripts/check`.
- Preserve the public install commands `./scripts/install` (AGY) and `./scripts/install-codex` (Codex). See [packaging](./plugins/README.md).

Run `./scripts/check` to verify changes. For installed or packaged AGY tests, use
`node ui/harness/host-server.mjs --agy-plugin <plugin-directory>` (see [harness](./ui/harness/README.md)).
Do not launch Antigravity with a temporary home or a disposable desktop profile. Its
account sync can trigger macOS Keychain prompts for unrelated plugins. Report local
harness results separately from desktop testing in an existing signed-in session.
