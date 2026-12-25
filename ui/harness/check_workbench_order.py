"""Run with Python Playwright and UI dependencies. Build only the workbench, in memory."""

import os
from pathlib import Path
import subprocess

from playwright.sync_api import sync_playwright


def bundle():
    return subprocess.check_output(
        ["node", "--input-type=module", "-e", """
            import { build } from 'vite'
            const [out] = await build({configFile: false, logLevel: 'error', build: {
              write: false, lib: {entry: 'src/workbench.ts', name: 'wb', formats: ['iife']}
            }})
            process.stdout.write(out.output[0].code)
        """],
        cwd=Path(__file__).resolve().parents[1],
        text=True,
    )


# Hold a real workbench callback open while another UI action is dispatched.
MOUNT = """mode => {
  const host = document.createElement('aside')
  document.body.replaceChildren(host)
  const groups = ['g', 'h'].map((id, i) => ({id, title: id, sortOrder: i * 10, color: 'sky'}))
  let card = {
    id: 'a', docId: 'book', groupId: 'g', sourceOrigin: 'local', title: 'Original',
    sortOrder: 0, role: 'excerpt', color: 'amber', pin: {}, bodyMarkdown: '',
    anchors: ['first', 'second'].map(id => ({
      id, kind: 'flow', docId: 'book', chapterHref: 'one', startBlockId: id, quote: {exact: id}
    }))
  }
  const gate = Promise.withResolvers()
  const state = window.scenario = {
    waiting: false, edits: [], groups: [], errors: [],
    finish: async () => {
      gate.resolve()
      await api.flushStrict()
      return {edits: state.edits, groups: state.groups, errors: state.errors}
    }
  }
  async function hold() {
    state.waiting = true
    await gate.promise
  }
  function receive(input) {
    card = {...card, ...input}
    api.setCards([card])
    return card
  }
  const api = wb.mountWorkbench(host, [card], groups, {
    book: {docId: 'book'}, isCardPinned: () => mode === 'pin-race',
    onBeforeReorder: async () => {
      if (mode === 'pin-race') {
        await hold()
        receive({color: 'emerald', pin: {pinned: true, xRatio: 0.77, yRatio: 0.2}})
      }
    },
    onSaveCardsBatch: async ([input]) => { await hold(); receive(input) },
    onSaveCard: async input => {
      state.edits.push(input)
      if (mode === 'draft') await hold()
      return receive(input)
    },
    onTogglePin: input => { state.pin = input.groupId },
    onDeleteCard: async () => {
      state.deletedAfter = state.edits.length
      api.setCards([])
    },
    onUpdateGroups: next => { state.groups = next.map(g => g.id) },
    onFlushGroups: async () => {},
    onError: e => state.errors.push(String(e))
  }, new AbortController().signal)
}"""


def main():
    source = bundle()
    with sync_playwright() as pw:
        browser = pw.chromium.launch(executable_path=os.environ.get("CHROMIUM_PATH"))
        page = browser.new_page()
        page.set_default_timeout(3000)
        page.add_script_tag(content=source)
        page.evaluate(MOUNT, "move")
        page.locator(".wb-group-select").select_option("h")
        page.wait_for_function("scenario.waiting")
        page.locator(".wb-card [data-color=rose]").click()
        page.locator("[data-wb-rm-anchor='0']").click()
        page.locator("[data-wb-pin]").click()
        early = page.evaluate("scenario.edits.length")
        moved = page.evaluate("scenario.finish()")
        pinned = page.evaluate("scenario.pin")

        page.evaluate(MOUNT, "move")
        page.locator(".wb-group-select").select_option("h")
        page.wait_for_function("scenario.waiting")
        page.locator(".wb-card [data-color=sky]").click()
        page.locator("[data-wb-delete]").click()
        page.evaluate("scenario.finish()")
        assert page.evaluate("scenario.deletedAfter") == 1
        assert page.locator(".wb-card").count() == 0

        page.evaluate(MOUNT, "draft")
        page.locator(".wb-title-input").fill("New title")
        page.locator("[data-group-id=h] [data-group-move='-1']").click()
        page.wait_for_function("scenario.waiting")
        page.locator("[data-wb-new-group]").click()
        created = page.evaluate("scenario.groups.at(-1)")
        reordered = page.evaluate("scenario.finish()")

        page.evaluate(MOUNT, "pin-race")
        page.locator(".wb-title-input").fill("Typed while pin moves")
        page.wait_for_timeout(520)
        pin_raced = page.evaluate("scenario.finish()")
        browser.close()

    assert not moved["errors"] and not reordered["errors"] and not pin_raced["errors"], (
        moved, reordered, pin_raced
    )
    assert pin_raced["edits"][0]["title"] == "Typed while pin moves", pin_raced
    assert pin_raced["edits"][0]["color"] == "emerald" and pin_raced["edits"][0]["pin"]["xRatio"] == 0.77, pin_raced
    assert early == 0 and pinned == "h", (early, pinned, reordered["groups"])
    assert len(moved["edits"]) == 2
    assert all(edit["groupId"] == "h" and edit["color"] == "rose" for edit in moved["edits"])
    assert [a["id"] for a in moved["edits"][-1]["anchors"]] == ["second"]
    assert created not in ("g", "h") and reordered["groups"] == ["h", "g", created], reordered
    assert reordered["edits"][0]["title"] == "New title"
    print("Delayed workbench saves passed")


if __name__ == "__main__":
    main()
