"""Optional browser checks against the bundled pane and a temporary local library."""

from contextlib import contextmanager
import os
from pathlib import Path
import subprocess
from tempfile import TemporaryDirectory

from playwright.sync_api import expect, sync_playwright


@contextmanager
def host(*args, codex=False):
    env = {k: v for k, v in os.environ.items() if not k.startswith(("AGY_SIDEREAD_", "SIDEREAD_"))}
    if codex:
        env["SIDEREAD_HOST"] = "codex"
    proc = subprocess.Popen(
        ["node", "ui/harness/host-server.mjs", *args], stdout=subprocess.PIPE, text=True, env=env
    )
    try:
        url = proc.stdout.readline().strip().removeprefix("HARNESS_URL=")
        assert url.startswith("http://127.0.0.1:")
        yield url
    finally:
        proc.terminate()
        proc.wait(timeout=10)


def keyboard(page, pane):
    by_id = pane.get_by_test_id
    find = pane.locator
    press = page.keyboard.press
    by_id("reader-toc-btn").click()
    by_id("drawer-tab-toc").focus()
    press("ArrowRight")
    press("ArrowRight")
    expect(by_id("drawer-tab-highlights")).to_be_focused()
    expect(by_id("drawer-tab-toc")).to_have_attribute("aria-selected", "true")
    press("Enter")
    expect(by_id("drawer-tab-highlights")).to_have_attribute("aria-selected", "true")
    by_id("drawer-tab-search").click()
    expect(by_id("drawer-search-input")).to_be_focused()
    by_id("drawer-search-input").fill("材料")
    expect(find("[data-result]")).to_have_count(2)
    by_id("drawer-tab-toc").click()
    expect(find("[role=tree]")).to_be_visible()
    by_id("drawer-tab-search").click()
    expect(by_id("drawer-search-input")).to_have_value("材料")
    by_id("drawer-tab-search").focus()
    press("Escape")
    expect(by_id("reader-toc-btn")).to_be_focused()
    by_id("reader-typo-btn").click()
    find("[data-pref=serif]").focus()
    press("ArrowRight")
    expect(find("[data-pref=sans]")).to_be_focused()
    expect(find("[data-pref=sans]")).to_have_attribute("aria-checked", "true")
    press("Escape")
    expect(by_id("reader-typo-btn")).to_be_focused()
    by_id("reader-workbench-toggle").click()
    bar = find(".workbench-splitter")
    bar.focus()
    press("Home")
    expect(bar).to_have_attribute("aria-valuenow", "160")
    press("ArrowUp")
    expect(bar).to_have_attribute("aria-valuenow", "180")
    page.set_viewport_size({"width": 1024, "height": 680})
    expect(bar).to_have_attribute("aria-orientation", "vertical")
    bar.focus()
    press("ArrowLeft")
    expect(bar).to_have_attribute("aria-valuenow", "380")
    rect = bar.bounding_box()
    page.mouse.move(rect["x"] + 2, rect["y"] + 40)
    page.mouse.down()
    page.mouse.move(rect["x"] - 38, rect["y"] + 40, steps=6)
    expect(bar).to_have_attribute("aria-valuenow", "420")
    press("Escape")
    page.mouse.up()
    expect(bar).to_have_attribute("aria-valuenow", "380")
    find(".prose p").first.evaluate("""p => {
      getSelection().selectAllChildren(p)
      p.dispatchEvent(new MouseEvent('mouseup', {bubbles:true}))
    }""")
    expect(find(".sel-toolbar")).to_be_visible()
    press("Alt+F10")
    expect(find(".sel-toolbar [data-color]").first).to_be_focused()
    for _ in range(4):
        press("ArrowRight")
    expect(find(".sel-toolbar [data-pin-excerpt]")).to_be_focused()
    press("ArrowRight")
    expect(find(".sel-toolbar [data-fold-sel]")).to_be_focused()
    press("ArrowRight")
    expect(find(".sel-toolbar [data-note]")).to_be_focused()
    press("Escape")
    expect(find(".sel-toolbar")).to_have_count(0)
    by_id("reader-new-synthesis").click()
    title = find(".pin-title-input").first
    title.fill("一条草稿")
    press("Alt+Space")
    expect(find("[data-dock-card]")).to_have_count(1)
    expect(find("[data-dock-card]")).to_be_focused()
    press("Alt+Space")
    expect(title).to_have_value("一条草稿")


def manuscript_links(page, folder):
    # An unmapped citation must stay inside the reader even when the host can open URLs.
    url = f"https://sideread.invalid/read/{'a' * 32}/{'b' * 32}"
    book = Path(folder) / "draft.md"
    book.write_text(f"[Citation]({url}) and [Website](https://example.org/)", encoding="utf8")
    with host(codex=True) as origin:
        page.goto(origin)
        page.evaluate("""async path => {
          const h = window.__sidereadHarness
          await h.ready
          await h.openTarget({markdownPath: path})
        }""", str(book))
        pane = page.frame_locator("#sideread-frame")
        pane.get_by_role("link", name="Citation").click()
        expect(pane.locator(".error-banner")).to_contain_text("本机没有此引文")
        pane.get_by_role("link", name="Website").click()
        page.wait_for_function("window.__sidereadHarness.events.some(e => e.type === 'ui/open-link')")
        opened = page.evaluate("""window.__sidereadHarness.events
            .filter(e => e.type === 'ui/open-link').map(e => e.params.url)""")
        assert opened == ["https://example.org/"], opened


def main():
    with TemporaryDirectory() as folder, host() as url, sync_playwright() as pw:
        book = Path(folder) / "reader.md"
        book.write_text("# 试读\n\n文字选区。\n\n## 材料\n\n材料摘录。\n", encoding="utf8")
        browser = pw.chromium.launch(executable_path=os.environ.get("CHROMIUM_PATH"))
        page = browser.new_page(viewport={"width": 420, "height": 620})
        errors = []
        page.on("pageerror", lambda error: errors.append(str(error)))
        page.goto(url)
        page.evaluate("""async path => {
          await window.__sidereadHarness.ready
          await window.__sidereadHarness.openTarget({markdownPath: path})
        }""", str(book))
        pane = page.frame_locator("#sideread-frame")
        keyboard(page, pane)
        expect(pane.locator(".error-banner")).to_be_hidden()
        manuscript_links(page, folder)
        assert not errors, errors
        browser.close()
        print("SideRead browser checks passed")


if __name__ == "__main__":
    main()
