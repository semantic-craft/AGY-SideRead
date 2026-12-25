import { z } from 'zod'
import { App, applyDocumentTheme, applyHostStyleVariables } from '@modelcontextprotocol/ext-apps'
import type { CallToolResult } from '@modelcontextprotocol/sdk/types.js'
import { escapeHTML, state, ToolQueue } from './state.ts'
import type {
  PassageResult, Appearance, Book, BookInput, BookListInput, BookOpening, Bootstrap, Chapter, ContextInput,
  ListCardsInput, OpenTarget, Prefs, Progress, ReadingCard, SavedHighlight,
  SaveReaderStateInput, SearchResult, SearchScope, UpsertCardInput,
} from './state.ts'

import type { Batch, Receipt } from './workspace-edits.ts'

type Tools = {
  workspace_batch: [Batch, Receipt]
  workspace_channel: [
    { panelId: string; docId: string; op: 'poll' | 'ack' | 'close'; commandId?: string; result?: string },
    { commandId?: string; command?: string },
  ]
  bootstrap: [Record<string, never>, Bootstrap]
  clear_recommendations: [Record<string, never>, { ok: boolean }]
  list_books: [BookListInput, { items: Book[]; total: number }]
  open_book: [BookInput, BookOpening & { reusePattern?: string }]
  resolve_link: [{ url: string }, OpenTarget]
  passages: [{ docId: string; query: string; offset: number; limit: number; ranking?: string }, PassageResult]
  citation: [{ docId: string; chapterHref: string; quotes: string[] }, { author?: string; article?: string; printedPage?: string; page: number }]
  get_chapter: [{ docId: string; chapterHref?: string; spineIndex?: number }, Chapter]
  get_asset: [{ docId: string; assetHref: string }, { dataUri: string; mimeType: string }]
  save_progress: [Progress, { ok: boolean }]
  save_prefs: [Prefs, { ok: boolean }]
  list_highlights: [{ docId: string; chapterHref?: string; limit?: number; offset?: number }, { highlights: SavedHighlight[]; hasMore?: boolean }]
  upsert_card: [UpsertCardInput, { card: ReadingCard }]
  delete_card: [{ id: string }, { ok: boolean }]
  list_cards: [ListCardsInput, { cards: ReadingCard[]; hasMore?: boolean }]
  save_reader_state: [SaveReaderStateInput, { ok: boolean }]
  search_book: [{ docId: string; query: string; scope: SearchScope; chapterHref?: string }, SearchResult]
  build_context: [ContextInput, { pillLabel: string; markdownText: string }]
}
export const app = new App({ name: 'SideRead', version: '0.2.0' }, { tools: { listChanged: true } })
const queue = new ToolQueue()
const scheme = typeof matchMedia === 'function' ? matchMedia('(prefers-color-scheme: dark)') : undefined
let hostTheme: Appearance | undefined
let caps: ReturnType<App['getHostCapabilities']>

export const canAttach = () => Boolean(caps?.updateModelContext)
export const canMessage = () => Boolean(caps?.message)
export const canOpenLinks = () => Boolean(caps?.openLinks)

export function clearError() {
  const banner = document.querySelector<HTMLElement>('.error-banner')!
  banner.hidden = true
  banner.replaceChildren()
}

export function reportError(error: unknown) {
  if (error instanceof Error && error.name === 'AbortError') return
  const banner = document.querySelector<HTMLElement>('.error-banner')!
  const message = document.createElement('span')
  message.textContent = error instanceof Error ? error.message : String(error)
  const close = document.createElement('button')
  close.type = 'button'
  close.className = 'icon-btn'
  close.setAttribute('aria-label', '关闭提示')
  close.textContent = '×'
  close.onclick = () => { banner.hidden = true }
  banner.replaceChildren(message, close)
  banner.hidden = false
}

export function applyPrefs() {
  const root = document.documentElement
  const { themeMode, fontFamily, fontSize, lineHeight } = state.prefs
  const appearance = themeMode === 'host' ? hostTheme ?? (scheme?.matches ? 'dark' : 'light') : themeMode
  applyDocumentTheme(appearance)
  root.dataset.appearance = appearance
  root.dataset.themeMode = themeMode
  root.style.colorScheme = appearance
  root.style.setProperty('--sr-font-reading', `var(--sr-font-${fontFamily})`)
  root.style.setProperty('--sr-reading-size', `${fontSize}px`)
  root.style.setProperty('--sr-reading-lh', String(lineHeight))
}

function applyHost(ctx: ReturnType<App['getHostContext']>) {
  if (ctx?.theme) {
    hostTheme = ctx.theme
    applyDocumentTheme(ctx.theme)
  }
  if (ctx?.styles?.variables) applyHostStyleVariables(ctx.styles.variables)
  applyPrefs()
}

function decode<T>(result: CallToolResult): T {
  const text = result.content.find(item => item.type === 'text')?.text
  if (result.isError) throw new Error(text || 'SideRead 操作失败')
  if (result.structuredContent != null) return result.structuredContent as T
  if (text) return JSON.parse(text) as T
  throw new Error('SideRead 返回了空响应')
}

// OpenAI host extensions are outside the MCP Apps SDK's standard request union.
export function advertiseBooks(preferred: string[]) {
  const req = { method: 'openai/deepLink/setReusePatterns', params: { preferred } }
  void app.request(req as Parameters<App['request']>[0], z.object({}), { timeout: 3000 }).catch(() => {
    // Older hosts still support switching books within this pane.
  })
}

export async function connect(onOpen: (target?: OpenTarget) => void, onCancel: () => void, onLink: (url: string) => void) {
  let connected = false
  let target: OpenTarget | undefined
  let openError: unknown
  const open = () => {
    onOpen(target)
    if (openError !== undefined) reportError(openError)
  }
  app.setNotificationHandler(z.object({
    method: z.literal('openai/notifications/deepLink'),
    params: z.object({ url: z.string() }),
  }), ({ params }) => onLink(params.url))
  app.ontoolinput = clearError
  app.ontoolresult = result => {
    openError = undefined
    try {
      target = decode<OpenTarget>(result)
    } catch (error) {
      target = undefined
      openError = error
    }
    if (connected) open()
  }
  app.ontoolcancelled = () => {
    target = undefined
    openError = undefined
    if (connected) onCancel()
  }
  app.onhostcontextchanged = ctx => applyHost(ctx)
  await app.connect()
  caps = app.getHostCapabilities()
  applyHost(app.getHostContext())
  scheme?.addEventListener('change', applyPrefs)
  connected = true
  open()
}

export function call<K extends keyof Tools>(name: K, args: Tools[K][0], signal?: AbortSignal): Promise<Tools[K][1]> {
  return queue.run(async () => {
    const result = await app.callServerTool({ name: `sideread_app_${name}`, arguments: args }, { signal })
    signal?.throwIfAborted()
    return decode<Tools[K][1]>(result)
  }, signal, name === 'get_asset')
}

let attached: string | undefined
let pairing: string | undefined
let contextUpdates = Promise.resolve()
function pushContext() {
  contextUpdates = contextUpdates.catch(() => {}).then(async () => {
    const content = [attached, pairing].flatMap(text => text ? [{ type: 'text' as const, text }] : [])
    await app.updateModelContext({ content })
  })
  return contextUpdates
}
export function updateContext(text?: string) {
  attached = text
  return pushContext()
}
export function updatePairing(text?: string) {
  pairing = text
  return pushContext()
}

export async function sendQuestion(text: string) {
  const result = await app.sendMessage({ role: 'user', content: [{ type: 'text', text }] })
  if (result.isError) throw new Error('无法向对话发送提问')
}

export async function openLink(url: string) {
  if (!canOpenLinks()) return
  const result = await app.openLink({ url })
  if (result.isError) throw new Error('无法打开链接')
}

let savingPrefs = Promise.resolve()

export function savePrefs(prefs: Prefs) {
  state.prefs = prefs
  applyPrefs()
  savingPrefs = savingPrefs.then(() => call('save_prefs', prefs)).then(() => {}, reportError)
}

export const prefsSaved = () => savingPrefs

export { escapeHTML }
