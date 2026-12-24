import { bookTabs } from './books.ts'
import { advertiseBooks, applyPrefs, call, clearError, connect, prefsSaved, reportError } from './api.ts'
import { mountReader } from './reader.ts'
import { mountShelf } from './shelf.ts'
import { state } from './state.ts'
import type { BookInput, Bootstrap, Jump, OpenTarget } from './state.ts'
import './styles.css'

const view = document.querySelector<HTMLElement>('.view')!
let screen = new AbortController()
let request: AbortController | undefined
let reader: ReturnType<typeof mountReader> | undefined

function followLink(url: string) {
  void run(async signal => {
    const target = await call('resolve_link', { url }, signal)
    await activate(target, signal)
  })
}

const tabs = bookTabs(view, targetDocId => {
  void run(signal => activate({ initialView: 'reader', targetDocId }, signal))
}, followLink, advertiseBooks)

function switchScreen() {
  screen.abort()
  screen = new AbortController()
  view.onclick = null
  view.inert = false
  return screen.signal
}

function rememberProgress() {
  const progress = reader?.current()
  const current = state.boot?.recent?.find(book => book.docId === progress?.docId)
  if (current && progress) {
    current.hasProgress = true
    current.progressPct = progress.percent
  }
}

function shelf(boot: Bootstrap, query = '') {
  reader = undefined
  mountShelf(view, boot, input => run(signal => open(input, signal)), switchScreen(), query)
  if (boot.deepLinks) tabs.shelf()
}

async function open(input: BookInput, signal: AbortSignal, target?: OpenTarget) {
  const opening = await call('open_book', input, signal)
  const { book, progress, initialChapter } = opening
  const [href, fragment] = target?.targetChapterHref?.split(/#(.*)/s, 2) ?? []
  let chapter = initialChapter
  if (href && href !== initialChapter.chapterHref) {
    chapter = await call('get_chapter', { docId: book.docId, chapterHref: href }, signal)
  }
  const savedChapter = progress.chapterHref === chapter.chapterHref
  const blockId = target?.targetBlockId || (savedChapter ? progress.blockId : undefined)
  const savedBlock = savedChapter && blockId === progress.blockId && !fragment
  let decoded = fragment
  if (fragment) {
    try { decoded = decodeURIComponent(fragment) } catch { decoded = fragment }
  }
  const jump: Jump = { blockId, fragment: decoded, offsetRatio: savedBlock ? progress.offsetRatio : undefined }
  if (target && 'reference' in target && target.reference && blockId) {
    jump.pulse = true
    jump.passage = true
    jump.offsetRatio = undefined
  }
  signal.throwIfAborted()
  const boot = state.boot!
  const recent = boot.recent ?? []
  const old = recent.find(item => item.docId === book.docId)
  boot.recent = [{ ...book, coverDataUri: book.coverDataUri ?? old?.coverDataUri, hasProgress: Boolean(progress.updatedAt), progressPct: progress.percent },
    ...recent.filter(item => item.docId !== book.docId)].slice(0, 24)
  reader = mountReader(view, opening, chapter, jump, () => {
    void run(async signal => {
      await reader?.finish()
      signal.throwIfAborted()
      rememberProgress()
      let boot = state.boot!
      try {
        const refreshed = await call('bootstrap', {}, signal)
        state.boot = refreshed
        state.prefs = refreshed.prefs
        applyPrefs()
        boot = refreshed
      } catch (error) {
        if (signal.aborted) throw error
      }
      shelf(boot)
    })
  }, switchScreen(), nextTarget => {
    if (!nextTarget.targetDocId) return
    void run(async signal => {
      await reader?.finish()
      signal.throwIfAborted()
      rememberProgress()
      await open({ docId: nextTarget.targetDocId! }, signal, nextTarget)
    })
  })
  tabs.open(book, opening.reusePattern)
  if (target?.targetQuery?.trim()) reader.drawer('search', target.targetQuery)
}

async function activate(target: OpenTarget | undefined, signal: AbortSignal) {
  await reader?.finish()
  await prefsSaved()
  signal.throwIfAborted()
  const boot = await call('bootstrap', {}, signal)
  state.boot = boot
  state.prefs = boot.prefs
  applyPrefs()
  if (target?.initialView === 'reader' && target.targetDocId) {
    try {
      await open({ docId: target.targetDocId }, signal, target)
      return
    } catch (error) {
      if (signal.aborted) throw error
      reportError(error)
    }
  }
  shelf(boot, target?.targetQuery?.trim())
}

async function run(task: (signal: AbortSignal) => Promise<void>) {
  request?.abort()
  clearError()
  const controller = new AbortController()
  request = controller
  view.setAttribute('aria-busy', 'true')
  if (reader) view.inert = true
  try {
    await task(controller.signal)
  } catch (error) {
    if (!controller.signal.aborted) {
      reportError(error)
      if (reader) reader.resume()
      if (!state.boot) notice('SideRead 无法载入书库', () => { void run(signal => activate(undefined, signal)) })
    }
  } finally {
    if (request === controller) {
      view.inert = false
      view.setAttribute('aria-busy', 'false')
    }
  }
}

function notice(message: string, retry?: () => void) {
  const title = document.createElement('div')
  title.className = 'empty-state'
  title.textContent = message
  if (retry) {
    const button = document.createElement('button')
    button.type = 'button'
    button.className = 'icon-btn is-subtle'
    button.textContent = '重试'
    button.onclick = retry
    title.append(' ', button)
  }
  view.replaceChildren(title)
  view.setAttribute('aria-busy', 'false')
}

applyPrefs()
if (window.parent === window) {
  notice('请在 Codex 或 Antigravity 中打开 SideRead。')
} else {
  const launch = (target?: OpenTarget) => { void run(signal => activate(target, signal)) }
  const cancelled = () => {
    request?.abort()
    if (reader) reader.resume()
    else if (!state.boot) launch()
  }
  void connect(launch, cancelled, followLink).catch(error => {
    reportError(error)
    notice('SideRead 无法连接宿主')
  })
}
