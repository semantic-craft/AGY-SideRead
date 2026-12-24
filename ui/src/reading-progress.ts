import type { Jump, OpenTarget, Progress } from './state.ts'

// open_sideread can run before the outgoing reader finishes its writes.
// open_book runs afterwards and owns the position for a resume.
export function openingJump(progress: Progress, target?: OpenTarget): Jump {
  const explicit = target?.resume ? undefined : target
  const [href, fragment] = explicit?.targetChapterHref?.split(/#(.*)/s, 2) ?? []
  const sameChapter = !href || href === progress.chapterHref
  const blockId = explicit?.targetBlockId || (sameChapter ? progress.blockId : undefined)
  const jump: Jump = { href, blockId, fragment }
  if (fragment) {
    try { jump.fragment = decodeURIComponent(fragment) } catch { /* keep the literal fragment */ }
  }
  if (explicit?.reference && blockId) {
    jump.pulse = true
    jump.passage = true
  } else if (sameChapter && blockId === progress.blockId && !fragment) {
    jump.offsetRatio = progress.offsetRatio
  }
  return jump
}

// One writer per mounted reader. A completed page turn is durable as soon
// as its write finishes, even if the view is still settling its scroll.
export class ReadingProgress {
  private chapterHref: string
  private lastKey = ''
  private pending = Promise.resolve()
  private readonly persist: (progress: Progress) => Promise<unknown>
  private readonly reportError: (error: unknown) => void

  constructor(initial: Progress, persist: (progress: Progress) => Promise<unknown>, reportError: (error: unknown) => void) {
    this.chapterHref = initial.chapterHref
    this.persist = persist
    this.reportError = reportError
  }

  present(progress: Progress) {
    if (progress.chapterHref !== this.chapterHref) void this.save(progress)
  }

  save(progress: Progress) {
    this.chapterHref = progress.chapterHref
    const key = JSON.stringify(progress)
    if (key !== this.lastKey) {
      this.lastKey = key
      this.pending = this.pending.then(() => this.persist(progress)).then(() => {}, error => {
        if (this.lastKey === key) this.lastKey = ''
        this.reportError(error)
      })
    }
    return this.pending
  }

  settled() {
    return this.pending
  }
}
