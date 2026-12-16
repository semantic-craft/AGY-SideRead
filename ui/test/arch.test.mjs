import assert from 'node:assert/strict'
import { readdirSync, readFileSync } from 'node:fs'
import path from 'node:path'
import { test } from 'node:test'
import { fileURLToPath } from 'node:url'
import ts from 'typescript'

const UI_ROOT = fileURLToPath(new URL('..', import.meta.url))
const SRC_DIR = path.join(UI_ROOT, 'src')
const PANE_HTML = path.join(UI_ROOT, 'pane.html')
const KEBAB_CASE_RE = /^[a-z][a-z0-9]*(?:-[a-z0-9]+)*$/
const HARNESS_IMPORT_RE = /(?:^|\/)harness(?:\/|$)/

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

  function checkModuleSpecifier(specifier) {
    const text = stringText(specifier)
    if (text && HARNESS_IMPORT_RE.test(text)) {
      violations.push(`${locationOf(sf, specifier)}: forbidden import from ui/harness/ "${text}" (harness is dev/test-only and must never be bundled into pane.html)`)
    }
  }

  function visit(node) {
    if ((ts.isImportDeclaration(node) || ts.isExportDeclaration(node)) && node.moduleSpecifier) {
      checkModuleSpecifier(node.moduleSpecifier)
    }

    if (ts.isCallExpression(node) && node.expression.kind === ts.SyntaxKind.ImportKeyword) {
      checkModuleSpecifier(node.arguments[0])
    }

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

function unwrapExpression(expr) {
  let current = expr
  while (
    current &&
    (ts.isAsExpression(current) || ts.isSatisfiesExpression(current) || ts.isParenthesizedExpression(current))
  ) {
    current = current.expression
  }
  return current
}

function propertyNameText(name) {
  if (ts.isIdentifier(name) || ts.isStringLiteralLike(name)) return name.text
  return undefined
}

function auditSelectorsRegistry(selectorsSource, consumerSources) {
  const sf = ts.createSourceFile('src/selectors.ts', selectorsSource, ts.ScriptTarget.Latest, true, ts.ScriptKind.TS)
  const violations = []
  let entries

  for (const stmt of sf.statements) {
    if (!ts.isVariableStatement(stmt)) continue
    const isExported = stmt.modifiers?.some(mod => mod.kind === ts.SyntaxKind.ExportKeyword)
    if (!isExported) continue
    for (const decl of stmt.declarationList.declarations) {
      if (!ts.isIdentifier(decl.name) || decl.name.text !== 'TEST_IDS' || !decl.initializer) continue
      const obj = unwrapExpression(decl.initializer)
      if (!obj || !ts.isObjectLiteralExpression(obj)) {
        violations.push(`${locationOf(sf, decl)}: TEST_IDS must be initialized with an object literal`)
        return violations
      }
      entries = []
      const seenValues = new Map()
      for (const prop of obj.properties) {
        if (!ts.isPropertyAssignment(prop)) {
          violations.push(`${locationOf(sf, prop)}: TEST_IDS entry must be a key: "value" property assignment`)
          continue
        }
        const key = propertyNameText(prop.name)
        const value = stringText(prop.initializer)
        if (!key) {
          violations.push(`${locationOf(sf, prop.name)}: TEST_IDS key must be a static identifier or string literal`)
          continue
        }
        if (!value || !KEBAB_CASE_RE.test(value)) {
          violations.push(`${locationOf(sf, prop.initializer)}: TEST_IDS.${key} value ${JSON.stringify(value)} must be a non-empty kebab-case string`)
          continue
        }
        const priorKey = seenValues.get(value)
        if (priorKey) {
          violations.push(`${locationOf(sf, prop.initializer)}: TEST_IDS.${key} duplicates value "${value}" already assigned to TEST_IDS.${priorKey}`)
          continue
        }
        seenValues.set(value, key)
        entries.push({ key, value, node: prop })
      }
    }
  }

  if (!entries || entries.length === 0) {
    violations.push('src/selectors.ts: missing non-empty exported TEST_IDS object literal')
    return violations
  }

  const referenced = new Set()
  for (const { fileName, source } of consumerSources) {
    const consumerSf = ts.createSourceFile(fileName, source, ts.ScriptTarget.Latest, true, ts.ScriptKind.TS)
    function visit(node) {
      if (ts.isPropertyAccessExpression(node) && ts.isIdentifier(node.expression) && node.expression.text === 'TEST_IDS') {
        referenced.add(node.name.text)
      } else if (ts.isElementAccessExpression(node) && ts.isIdentifier(node.expression) && node.expression.text === 'TEST_IDS') {
        const key = stringText(node.argumentExpression)
        if (key) referenced.add(key)
      }
      ts.forEachChild(node, visit)
    }
    visit(consumerSf)
  }

  for (const entry of entries) {
    if (!referenced.has(entry.key)) {
      violations.push(`${locationOf(sf, entry.node)}: TEST_IDS.${entry.key} ("${entry.value}") is never referenced in ui/src/`)
    }
  }

  return violations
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

test('ui/src/selectors.ts TEST_IDS are unique kebab-case strings and every key is referenced in ui/src/', () => {
  const selectorsPath = path.join(SRC_DIR, 'selectors.ts')
  const consumerFiles = listTypeScriptFiles(SRC_DIR).filter(file => file !== selectorsPath)
  const consumers = consumerFiles.map(file => ({
    fileName: path.relative(UI_ROOT, file),
    source: readFileSync(file, 'utf8'),
  }))
  const violations = auditSelectorsRegistry(readFileSync(selectorsPath, 'utf8'), consumers)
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

  const badHarnessImport = auditTypeScriptSource(
    'bad.ts',
    'import "../harness/host-server.mjs"; const h = import("../harness/host.html")',
  )
  assert.equal(badHarnessImport.length, 2)
  assert.match(badHarnessImport[0], /ui\/harness\//)
  assert.match(badHarnessImport[1], /ui\/harness\//)

  const badSelectors = auditSelectorsRegistry(
    'export const TEST_IDS = { good: "good-id", badCase: "Bad_Case", dup: "good-id", unused: "unused-id" } as const',
    [{ fileName: 'src/view.ts', source: 'const x = TEST_IDS.good' }],
  )
  assert.equal(badSelectors.length, 3)
  assert.match(badSelectors[0], /kebab-case/)
  assert.match(badSelectors[1], /duplicates/)
  assert.match(badSelectors[2], /never referenced/)
})
