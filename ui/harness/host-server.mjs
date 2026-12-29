import { spawn } from 'node:child_process'
import { existsSync, mkdtempSync, readFileSync, rmSync } from 'node:fs'
import http from 'node:http'
import os from 'node:os'
import path from 'node:path'
import { fileURLToPath } from 'node:url'
import { parseArgs } from 'node:util'

const HARNESS_DIR = path.dirname(fileURLToPath(import.meta.url))
const HOST_HTML_PATH = path.join(HARNESS_DIR, 'host.html')
const PANE_URI = 'ui://sideread/pane.html'
const MAX_RPC_BODY_BYTES = 2 * 1024 * 1024

// Start only SideRead. Launching a desktop host with a temporary HOME can
// trigger unrelated account sync and macOS keychain creation prompts.
function agyReader(root) {
  if (!root) throw new Error('--agy-plugin requires a plugin directory')
  const config = JSON.parse(readFileSync(path.join(root, 'mcp_config.json'), 'utf8'))
  const server = config.mcpServers?.sideread
  const readers = ['bin/agy-sideread', 'scripts/reader']
  // Older packages launched the original AGY reader without a host argument.
  const args = Array.isArray(server?.args) ? server.args : []
  const host = args[0] === 'SIDEREAD_HOST=agy' ? 'agy' : ''
  const launch = host ? args.slice(1) : args
  const reader = readers.find(file => launch[0] === '${PLUGIN_ROOT}/' + file)
  if (!reader || server.command !== '/usr/bin/env' || launch.length !== 2 ||
      launch[1] !== '--data-dir=${PLUGIN_DATA}') {
    throw new Error('unsupported SideRead AGY launch configuration')
  }
  return { binary: path.resolve(root, reader), host }
}

function parseCli(argv) {
  const { values } = parseArgs({
    args: argv,
    options: {
      binary: { type: 'string' },
      'agy-plugin': { type: 'string' },
      'data-dir': { type: 'string' },
      'zotero-dir': { type: 'string' },
      'workspace-test': { type: 'boolean', default: false },
      port: { type: 'string', default: '0' },
      html: { type: 'string' },
    },
    strict: true,
    allowPositionals: false,
  })
  const installed = values['agy-plugin'] !== undefined
  if (installed && ['binary', 'html', 'data-dir', 'zotero-dir'].some(key => values[key] !== undefined)) {
    throw new Error('--agy-plugin uses its own reader, embedded pane and temporary data directories')
  }
  const plugin = installed ? agyReader(values['agy-plugin']) : undefined
  const port = Number(values.port)
  if (!Number.isInteger(port) || port < 0 || port > 65535) {
    throw new Error(`invalid --port: ${values.port}`)
  }
  return {
    workspaceTest: values['workspace-test'],
    binary: plugin?.binary ?? path.resolve(values.binary ?? './bin/agy-sideread'),
    host: plugin?.host,
    dataDir: values['data-dir'] ? path.resolve(values['data-dir']) : undefined,
    zoteroDir: values['zotero-dir'] ? path.resolve(values['zotero-dir']) : undefined,
    port,
    html: installed ? undefined : path.resolve(values.html ?? 'internal/mcpapp/assets/pane.html'),
    htmlExplicit: values.html !== undefined,
    installed,
  }
}

class StdioMcpClient {
  constructor(binary, args, env) {
    this.nextId = 1
    this.pending = new Map()
    this.buffer = ''
    this.closed = false
    this.child = spawn(binary, args, { env, stdio: ['pipe', 'pipe', 'pipe'] })
    this.child.stdout.setEncoding('utf8')
    this.child.stdout.on('data', chunk => this.onStdout(chunk))
    this.child.stderr.on('data', chunk => process.stderr.write(chunk))
    this.child.on('error', err => this.failAll(err))
    this.child.on('exit', (code, signal) => {
      this.closed = true
      this.failAll(new Error(`agy-sideread exited (code=${code}, signal=${signal})`))
    })
  }

  onStdout(chunk) {
    this.buffer += chunk
    for (;;) {
      const nl = this.buffer.indexOf('\n')
      if (nl === -1) break
      const line = this.buffer.slice(0, nl).trim()
      this.buffer = this.buffer.slice(nl + 1)
      if (!line) continue
      let msg
      try {
        msg = JSON.parse(line)
      } catch {
        continue
      }
      if (msg.id === undefined || msg.id === null) continue
      const waiter = this.pending.get(msg.id)
      if (!waiter) continue
      this.pending.delete(msg.id)
      if (msg.error) {
        const err = new Error(msg.error.message || 'MCP request failed')
        err.code = msg.error.code
        err.data = msg.error.data
        waiter.reject(err)
      } else {
        waiter.resolve(msg.result)
      }
    }
  }

  failAll(err) {
    for (const waiter of this.pending.values()) waiter.reject(err)
    this.pending.clear()
  }

  request(method, params) {
    if (this.closed) return Promise.reject(new Error('MCP subprocess is closed'))
    const id = this.nextId++
    const payload = JSON.stringify({ jsonrpc: '2.0', id, method, params }) + '\n'
    return new Promise((resolve, reject) => {
      this.pending.set(id, { resolve, reject })
      this.child.stdin.write(payload, err => {
        if (err) {
          this.pending.delete(id)
          reject(err)
        }
      })
    })
  }

  notify(method, params) {
    if (this.closed) return
    const payload = JSON.stringify({ jsonrpc: '2.0', method, ...(params === undefined ? {} : { params }) }) + '\n'
    this.child.stdin.write(payload)
  }

  close() {
    if (this.closed) return
    this.closed = true
    try { this.child.stdin.end() } catch {}
    this.child.kill('SIGTERM')
  }
}

function readJsonBody(req) {
  return new Promise((resolve, reject) => {
    const chunks = []
    let bytes = 0
    req.on('data', chunk => {
      bytes += chunk.length
      if (bytes > MAX_RPC_BODY_BYTES) {
        reject(Object.assign(new Error('RPC body exceeds size limit'), { statusCode: 413 }))
        req.destroy()
        return
      }
      chunks.push(chunk)
    })
    req.on('end', () => {
      try {
        const text = Buffer.concat(chunks).toString('utf8')
        resolve(text ? JSON.parse(text) : {})
      } catch {
        reject(Object.assign(new Error('Invalid JSON body'), { statusCode: 400 }))
      }
    })
    req.on('error', reject)
  })
}

function sendJson(res, statusCode, body) {
  const payload = JSON.stringify(body)
  res.writeHead(statusCode, {
    'content-type': 'application/json; charset=utf-8',
    'cache-control': 'no-store',
  })
  res.end(payload)
}

function isAllowedTool(name) {
  return typeof name === 'string' && (name === 'open_sideread' || name.startsWith('sideread_app_'))
}

async function main() {
  const opts = parseCli(process.argv.slice(2))
  if (!existsSync(opts.binary)) {
    throw new Error(`binary not found: ${opts.binary}`)
  }

  const ownedTempDirs = []
  let dataDir = opts.dataDir
  if (!dataDir) {
    dataDir = mkdtempSync(path.join(os.tmpdir(), 'agy-sideread-harness-data-'))
    ownedTempDirs.push(dataDir)
  }
  let zoteroDir = opts.zoteroDir
  if (!zoteroDir) {
    const parent = mkdtempSync(path.join(os.tmpdir(), 'agy-sideread-harness-zotero-'))
    ownedTempDirs.push(parent)
    zoteroDir = path.join(parent, 'absent')
  }

  const childArgs = ['--data-dir', dataDir, '--zotero-dir', zoteroDir]
  if (opts.html && (opts.htmlExplicit || existsSync(opts.html))) {
    childArgs.push('--html-path', opts.html)
  }

  const cleanupTemp = () => {
    for (const dir of ownedTempDirs.splice(0)) {
      rmSync(dir, { recursive: true, force: true })
    }
  }

  const env = opts.installed
    ? { PATH: '/usr/bin:/bin', HOME: dataDir, SIDEREAD_HOST: opts.host, SIDEREAD_PASSAGES: '' }
    : process.env
  const mcp = new StdioMcpClient(opts.binary, childArgs, env)
  let server
  try {
    await mcp.request('initialize', {
      protocolVersion: '2025-11-25',
      capabilities: {},
      clientInfo: { name: 'agy-sideread-harness', version: '0.2.0' },
    })
    mcp.notify('notifications/initialized')
    if (opts.installed) {
      const { tools } = await mcp.request('tools/list')
      const open = tools.find(tool => tool.name === 'open_sideread')
      const entries = open?._meta?.['com.google.antigravity/ui']?.entrypoints ?? []
      if (!['aux_pane', 'global'].every(type => entries.some(entry => entry.type === type)) ||
          open?._meta?.['openai/ui'] || tools.some(tool => tool.name === 'sideread_reference')) {
        throw new Error('installed reader did not register the AGY entry points')
      }
    }

    let paneHtml
    try {
      const resource = await mcp.request('resources/read', { uri: PANE_URI })
      const entry = resource?.contents?.find(item => typeof item?.text === 'string')
      paneHtml = entry?.text
    } catch (err) {
      if (opts.installed) throw err
    }
    if (!paneHtml && opts.html && existsSync(opts.html)) {
      paneHtml = readFileSync(opts.html, 'utf8')
    }
    if (!paneHtml) {
      throw new Error(`unable to load pane HTML from ${PANE_URI}`)
    }

    const hostHtml = readFileSync(HOST_HTML_PATH, 'utf8')

    server = http.createServer(async (req, res) => {
      let url
      try {
        url = new URL(req.url ?? '/', 'http://127.0.0.1')
      } catch {
        res.writeHead(400, { 'content-type': 'text/plain; charset=utf-8' })
        res.end('Bad Request')
        return
      }
      if (req.method === 'GET' && url.pathname === '/favicon.ico') {
        res.writeHead(204)
        res.end()
        return
      }
      if (req.method === 'GET' && (url.pathname === '/' || url.pathname === '/index.html')) {
        res.writeHead(200, { 'content-type': 'text/html; charset=utf-8', 'cache-control': 'no-store' })
        res.end(hostHtml)
        return
      }
      if (req.method === 'GET' && url.pathname === '/pane.html') {
        res.writeHead(200, { 'content-type': 'text/html; charset=utf-8', 'cache-control': 'no-store' })
        res.end(paneHtml)
        return
      }
      if (req.method === 'GET' && url.pathname === '/health') {
        sendJson(res, 200, { ok: true })
        return
      }
      if (req.method === 'POST' && url.pathname === '/rpc') {
        try {
          const body = await readJsonBody(req)
          const name = body?.name
          const args = body?.arguments ?? {}
          const testCommand = opts.workspaceTest && name === 'sideread_act' && args.action === 'workspace'
          if (!testCommand && !isAllowedTool(name)) {
            sendJson(res, 400, { error: { code: -32602, message: `disallowed or invalid tool name: ${String(name)}` } })
            return
          }
          const result = await mcp.request('tools/call', { name, arguments: args })
          sendJson(res, 200, { result })
        } catch (err) {
          const status = err?.statusCode || 500
          sendJson(res, status, {
            error: {
              code: typeof err?.code === 'number' ? err.code : -32000,
              message: err instanceof Error ? err.message : String(err),
            },
          })
        }
        return
      }
      res.writeHead(404, { 'content-type': 'text/plain; charset=utf-8' })
      res.end('Not found')
    })

    await new Promise((resolve, reject) => {
      server.once('error', reject)
      server.listen(opts.port, '127.0.0.1', resolve)
    })
  } catch (err) {
    if (server) {
      try { server.close() } catch {}
    }
    mcp.close()
    cleanupTemp()
    throw err
  }

  const shutdown = () => {
    server.close(() => {
      mcp.close()
      cleanupTemp()
      process.exit(0)
    })
    setTimeout(() => {
      mcp.close()
      cleanupTemp()
      process.exit(0)
    }, 1500).unref()
  }
  process.on('SIGINT', shutdown)
  process.on('SIGTERM', shutdown)

  const addr = server.address()
  const actualPort = typeof addr === 'object' && addr ? addr.port : opts.port
  process.stdout.write(`HARNESS_URL=http://127.0.0.1:${actualPort}\n`)
}

main().catch(err => {
  process.stderr.write(`${err instanceof Error ? err.stack || err.message : String(err)}\n`)
  process.exit(1)
})
