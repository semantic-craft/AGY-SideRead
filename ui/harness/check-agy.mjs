// Exercise the installed plugin through the local host, without desktop sign-in.
import assert from 'node:assert/strict'
import { spawn } from 'node:child_process'
import { once } from 'node:events'
import { readFileSync } from 'node:fs'
import { createInterface } from 'node:readline'

const plugin = process.argv[2]
if (!plugin) throw new Error('usage: node ui/harness/check-agy.mjs AGY_PLUGIN_DIRECTORY')
const host = spawn(process.execPath, ['ui/harness/host-server.mjs', '--agy-plugin', plugin], {
  stdio: ['ignore', 'pipe', 'inherit'],
  // A developer's overrides must not change the installed pane or data directory.
  env: { ...process.env, AGY_SIDEREAD_HTML_PATH: 'ui/harness/host.html',
    AGY_SIDEREAD_DATA_DIR: '/dev/null/sideread', SIDEREAD_HOST: 'codex' },
  timeout: 30000,
})
const exited = once(host, 'exit')
try {
  const lines = createInterface({ input: host.stdout })
  const { value: line } = await lines[Symbol.asyncIterator]().next()
  assert.match(line ?? '', /^HARNESS_URL=http:\/\/127\.0\.0\.1:\d+$/)
  const pane = await fetch(line.slice('HARNESS_URL='.length) + '/pane.html')
  assert.equal(pane.status, 200)
  const expected = readFileSync('internal/mcpapp/assets/pane.html')
  assert.ok(expected.equals(Buffer.from(await pane.arrayBuffer())), 'installed pane differs from build')
  console.log('AGY installed plugin returned the embedded pane without a desktop host')
} finally {
  host.kill('SIGTERM')
  await exited
}
