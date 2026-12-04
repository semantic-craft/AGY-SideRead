import assert from 'node:assert/strict'
import { readdirSync, readFileSync } from 'node:fs'
import path from 'node:path'
import { test } from 'node:test'
import { fileURLToPath } from 'node:url'
import ts from 'typescript'

const UI_ROOT = fileURLToPath(new URL('..', import.meta.url))
const SRC_DIR = path.join(UI_ROOT, 'src')
const PANE_HTML = path.join(UI_ROOT, 'pane.html')

const FORBIDDEN_NETWORK = new Set(['fetch', 'XMLHttpRequest', 'WebSocket', 'EventSource'])
const FORBIDDEN_STORAGE = new Set(['localStorage', 'sessionStorage', 'indexedDB'])
const REQUIRED_EXT_APPS = ['App', 'applyDocumentTheme', 'applyHostStyleVariables']

function listTypeScriptFiles(dir) {
  const files = []
  for (const entry of readdirSync(dir, { withFileTypes: true })) {
    const fullPath = path.join(dir, entry.name)
    if (entry.isDirectory()) files.push(...listTypeScriptFiles(fullPath))
    else if (entry.name.endsWith('.ts')) files.push(fullPath)
  }
  return files.sort()
}

function locationOf(sourceFile, node) {
  const { line } = sourceFile.getLineAndCharacterOfPosition(node.getStart(sourceFile))
  return `${sourceFile.fileName}:${line + 1}`
}

function stringText(node) {
  return node && ts.isStringLiteralLike(node) ? node.text : undefined
}

function calleeName(expr) {
  if (ts.isIdentifier(expr)) return expr.text
  if (ts.isPropertyAccessExpression(expr)) return expr.name.text
  if (ts.isElementAccessExpression(expr)) return stringText(expr.argumentExpression)
  return undefined
}

function auditTypeScriptSource(fileName, source) {
  const sf = ts.createSourceFile(fileName, source, ts.ScriptTarget.Latest, true, ts.ScriptKind.TS)
  const violations = []
  let execCopyNode
  let queriesOpenDialog = false

  function visit(node) {
    if (ts.isIdentifier(node)) {
      if (FORBIDDEN_NETWORK.has(node.text)) {
        violations.push(`${locationOf(sf, node)}: forbidden network API "${node.text}" (strict CSP forbids outbound network calls; route through app-only MCP tools)`)
      } else if (FORBIDDEN_STORAGE.has(node.text)) {
        violations.push(`${locationOf(sf, node)}: forbidden browser storage "${node.text}" (Antigravity discards ephemeral browser storage; persist via server-side SQLite MCP tools)`)
      }
    }

    if (ts.isElementAccessExpression(node)) {
      const key = stringText(node.argumentExpression)
      if (key && FORBIDDEN_NETWORK.has(key)) {
        violations.push(`${locationOf(sf, node)}: forbidden network API "${key}" (strict CSP forbids outbound network calls; route through app-only MCP tools)`)
      } else if (key && FORBIDDEN_STORAGE.has(key)) {
        violations.push(`${locationOf(sf, node)}: forbidden browser storage "${key}" (Antigravity discards ephemeral browser storage; persist via server-side SQLite MCP tools)`)
      }
    }

    if (ts.isCallExpression(node)) {
      const name = calleeName(node.expression)
      const firstArg = stringText(node.arguments[0])
      if (name === 'createElement' && firstArg?.trim().toLowerCase() === 'iframe') {
        violations.push(`${locationOf(sf, node)}: forbidden createElement("iframe") (Antigravity strict CSP blocks nested iframes)`)
      }
      if (name === 'postMessage') {
        violations.push(`${locationOf(sf, node)}: forbidden postMessage() call (use @modelcontextprotocol/ext-apps SDK in ui/src/api.ts instead of manual bridges)`)
      }
      if (name === 'addEventListener' && firstArg === 'message') {
        violations.push(`${locationOf(sf, node)}: forbidden addEventListener("message", ...) (use @modelcontextprotocol/ext-apps SDK in ui/src/api.ts instead of manual bridges)`)
      }
      if (name === 'execCommand' && firstArg?.toLowerCase() === 'copy') {
        execCopyNode ??= node
      }
      if ((name === 'querySelector' || name === 'querySelectorAll') && firstArg?.includes('dialog[open]')) {
        queriesOpenDialog = true
      }
    }

    if (
      (ts.isStringLiteralLike(node) || ts.isTemplateHead(node) || ts.isTemplateMiddle(node) || ts.isTemplateTail(node)) &&
      /<iframe/i.test(node.text)
    ) {
      violations.push(`${locationOf(sf, node)}: forbidden "<iframe" literal (Antigravity strict CSP blocks nested iframes)`)
    }

    ts.forEachChild(node, visit)
  }

  visit(sf)

  if (execCopyNode && !queriesOpenDialog) {
    violations.push(`${locationOf(sf, execCopyNode)}: execCommand("copy") without dialog[open] lookup (mount fallback textarea inside document.querySelector("dialog[open]") ?? document.body so it works inside <dialog showModal()>)`)
  }

  return violations
}

function auditExtAppsImports(fileName, source) {
  const sf = ts.createSourceFile(fileName, source, ts.ScriptTarget.Latest, true, ts.ScriptKind.TS)
  const imported = new Set()
  for (const stmt of sf.statements) {
    if (!ts.isImportDeclaration(stmt)) continue
    if (!ts.isStringLiteral(stmt.moduleSpecifier) || stmt.moduleSpecifier.text !== '@modelcontextprotocol/ext-apps') continue
    const clause = stmt.importClause
    if (!clause || clause.isTypeOnly || !clause.namedBindings || !ts.isNamedImports(clause.namedBindings)) continue
    for (const spec of clause.namedBindings.elements) {
      if (!spec.isTypeOnly) imported.add((spec.propertyName ?? spec.name).text)
    }
  }
  return REQUIRED_EXT_APPS
    .filter(name => !imported.has(name))
    .map(name => `${fileName}: missing required "@modelcontextprotocol/ext-apps" value import "${name}"`)
}

function auditPaneHtml(fileName, html) {
  const violations = []
  if (/<iframe/i.test(html)) {
    violations.push(`${fileName}: forbidden "<iframe" tag (Antigravity strict CSP blocks nested iframes)`)
  }
  if (/<link\b/i.test(html)) {
    violations.push(`${fileName}: forbidden "<link>" tag (pane.html must bundle inline with zero external links)`)
  }
  if (/https?:\/\//i.test(html)) {
    violations.push(`${fileName}: forbidden external http(s):// URL (strict CSP forbids external origins)`)
  }
  return violations
}

test('ui/src/*.ts obeys strict CSP, storage, MCP App SDK, and dialog-safe clipboard invariants', () => {
  const files = listTypeScriptFiles(SRC_DIR)
  assert.ok(files.length > 0, 'expected TypeScript files under ui/src')
  const violations = files.flatMap(file => {
    const rel = path.relative(UI_ROOT, file)
    return auditTypeScriptSource(rel, readFileSync(file, 'utf8'))
  })
  assert.deepEqual(violations, [])
})

test('ui/src/api.ts imports required @modelcontextprotocol/ext-apps bindings', () => {
  const apiPath = path.join(SRC_DIR, 'api.ts')
  const violations = auditExtAppsImports('src/api.ts', readFileSync(apiPath, 'utf8'))
  assert.deepEqual(violations, [])
})

test('ui/pane.html has no iframe tags, link tags, or external HTTP(S) URLs', () => {
  const violations = auditPaneHtml('pane.html', readFileSync(PANE_HTML, 'utf8'))
  assert.deepEqual(violations, [])
})

test('architecture AST rules catch synthetic violations with file and rule diagnostics', () => {
  const badNetwork = auditTypeScriptSource('bad.ts', 'fetch("/x"); new WebSocket("ws://x"); new XMLHttpRequest(); new EventSource("/s")')
  assert.equal(badNetwork.length, 4)
  assert.match(badNetwork[0], /bad\.ts:1.*fetch/)

  const badIframe = auditTypeScriptSource('bad.ts', 'document.createElement("iframe"); const s = `<IFRAME src="x">`;')
  assert.equal(badIframe.length, 2)
  assert.match(badIframe[0], /createElement\("iframe"\)/)
  assert.match(badIframe[1], /<iframe/)

  const badBridge = auditTypeScriptSource('bad.ts', 'window.postMessage({}, "*"); window.addEventListener("message", () => {})')
  assert.equal(badBridge.length, 2)
  assert.match(badBridge[0], /postMessage/)
  assert.match(badBridge[1], /addEventListener\("message"/)

  const badStorage = auditTypeScriptSource('bad.ts', 'localStorage.setItem("a", "1"); sessionStorage.clear(); indexedDB.open("x")')
  assert.equal(badStorage.length, 3)

  const badCopy = auditTypeScriptSource('bad.ts', 'document.body.append(el); document.execCommand("copy")')
  assert.equal(badCopy.length, 1)
  assert.match(badCopy[0], /dialog\[open\]/)

  const goodCopy = auditTypeScriptSource('good.ts', '(document.querySelector("dialog[open]") ?? document.body).append(el); document.execCommand("copy")')
  assert.deepEqual(goodCopy, [])

  const missingSdk = auditExtAppsImports('src/api.ts', 'import { App } from "@modelcontextprotocol/ext-apps"')
  assert.equal(missingSdk.length, 2)
  assert.match(missingSdk[0], /applyDocumentTheme/)
  assert.match(missingSdk[1], /applyHostStyleVariables/)

  const badHtml = auditPaneHtml('pane.html', '<link rel="stylesheet" href="https://example.com/a.css"><iframe src="http://x"></iframe>')
  assert.equal(badHtml.length, 3)
})
