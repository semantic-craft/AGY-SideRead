import { call, canAttach, updatePairing } from './api.ts'
import { copyFallback } from './reader.ts'

type Receipt = { commandId: string; result: string }

async function copyPairing(text: string, signal: AbortSignal) {
  try {
    await navigator.clipboard.writeText(text)
  } catch {
    signal.throwIfAborted()
    copyFallback(text)
  }
}

export function pairWorkspace(
  root: HTMLElement, docId: string,
  execute: (panelId: string, commandId: string, command: unknown) => Promise<string>,
  signal: AbortSignal,
): void {
  const actions = root.querySelector<HTMLElement>('.wb-foot-actions')
  if (!actions || signal.aborted) return
  const button = document.createElement('button')
  button.type = 'button'
  button.className = 'tb-btn'
  button.dataset.workspacePair = ''
  const status = document.createElement('span')
  status.className = 'rail-meta'
  status.setAttribute('role', 'status')
  status.style.whiteSpace = 'normal'
  status.style.flexBasis = '100%'
  const footer = actions.closest<HTMLElement>('.wb-foot') ?? actions
  footer.style.flexWrap = actions.style.flexWrap = 'wrap'
  actions.append(button)
  footer.append(status)
  let disconnect: (() => void) | undefined
  let resume: (() => void) | undefined

  function show(label: string, message = '') {
    button.textContent = label
    button.classList.toggle('is-active', Boolean(disconnect))
    button.setAttribute('aria-pressed', String(Boolean(disconnect)))
    button.title = disconnect ? `${label}，点击断开本书与对话的配对` : '配对本书，允许对话操作当前编排台'
    button.setAttribute('aria-label', button.title)
    status.textContent = message
    status.hidden = !message
  }

  function start() {
    if (signal.aborted || document.hidden || root.inert) return
    if (!globalThis.crypto?.randomUUID) {
      show('配对', '当前窗口无法生成配对码')
      return
    }
    const panelId = crypto.randomUUID()
    const pair = { panelId, docId }
    const text = `SideRead 当前编排台配对信息 ${JSON.stringify(pair)}。仅对本书使用 sideread_act 的 workspace 操作，command 为 JSON 字符串，查询回执时沿用 commandId 并省略 command。`
    const attach = canAttach()
    const lifetime = new AbortController()
    let timer: number | undefined
    let ready = false
    let running = false
    let failures = 0
    let receipt: Receipt | undefined
    const handled = new Set<string>()
    const hint = attach ? '' : '配对信息已复制，请粘贴到当前对话'

    function stop(message = '') {
      if (lifetime.signal.aborted) return
      lifetime.abort()
      clearTimeout(timer)
      disconnect = resume = undefined
      show('配对', message)
      if (attach) void updatePairing().catch(() => {
        if (!signal.aborted && !disconnect) show('配对', '已断开，未能清除对话中的旧配对信息')
      })
      void call('workspace_channel', { ...pair, op: 'close' }).catch(() => {
        if (!signal.aborted && !disconnect) show('配对', '已停止轮询，未收到断开确认')
      })
    }

    async function run(commandId: string, raw: string) {
      if (document.hidden || root.inert) return '{"ok":false,"error":"panel_unavailable"}'
      try {
        const command: unknown = JSON.parse(raw)
        if (!command || typeof command !== 'object' || Array.isArray(command)) throw new Error()
        const result = await execute(panelId, commandId, command)
        if (typeof result === 'string' && result && new TextEncoder().encode(result).length <= 65536) return result
        return '{"ok":false,"error":"invalid_result"}'
      } catch {
        return '{"ok":false,"error":"command_failed"}'
      }
    }

    // Keep one request in flight. Retry a missing receipt without executing again.
    async function poll() {
      if (running || lifetime.signal.aborted || document.hidden) return
      running = true
      clearTimeout(timer)
      try {
        if (!receipt && root.inert) return
        if (!receipt) {
          const request = AbortSignal.any([lifetime.signal, AbortSignal.timeout(8000)])
          const next = await call('workspace_channel', { ...pair, op: 'poll' }, request)
          if (lifetime.signal.aborted) return
          if (!ready) {
            if (attach) await updatePairing(text)
            if (lifetime.signal.aborted) return
            ready = true
          }
          if (next.commandId !== undefined || next.command !== undefined) {
            const { commandId, command } = next
            if (typeof commandId !== 'string' || !/^[!-~]{1,64}$/.test(commandId) || typeof command !== 'string') {
              stop('配对响应无效，请重新配对')
              return
            }
            if (handled.has(commandId) || handled.size >= 128 || new TextEncoder().encode(command).length > 32768) {
              stop('配对指令重复或超出限制，请检查结果后再配对')
              return
            }
            handled.add(commandId)
            receipt = { commandId, result: await run(commandId, command) }
          }
        }
        if (lifetime.signal.aborted) return
        if (receipt) {
          await call('workspace_channel', { ...pair, op: 'ack', ...receipt },
            AbortSignal.any([lifetime.signal, AbortSignal.timeout(8000)]))
          receipt = undefined
        }
        if (lifetime.signal.aborted) return
        if (ready && (failures || button.textContent !== '已配对')) show('已配对', hint)
        failures = 0
      } catch {
        if (lifetime.signal.aborted) return
        if (!ready) stop('配对失败，请检查宿主连接后重试')
        else if (++failures >= 3) stop(receipt ? '操作回执未确认，请检查结果后再配对' : '连接中断，请重新配对')
        else show('重试中', receipt ? '正在重发操作回执' : '正在重新连接')
      } finally {
        running = false
        if (!lifetime.signal.aborted && !document.hidden) timer = window.setTimeout(poll, 1000)
      }
    }

    disconnect = () => stop()
    show('配对中')
    const begin = () => {
      if (lifetime.signal.aborted) return
      resume = () => void poll()
      resume()
    }
    if (attach) begin()
    else void copyPairing(text, lifetime.signal).then(begin, () => stop('复制失败，请允许剪贴板访问后重试'))
  }

  show('配对')
  button.addEventListener('click', () => disconnect ? disconnect() : start(), { signal })
  document.addEventListener('visibilitychange', () => {
    if (!document.hidden) resume?.()
  }, { signal })
  window.addEventListener('pagehide', () => disconnect?.(), { signal })
  signal.addEventListener('abort', () => disconnect?.(), { once: true })
}
