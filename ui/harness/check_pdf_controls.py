"""Exercise PDF commands, keyboard controls and selections against the Go-backed pane."""

import os
from pathlib import Path
from tempfile import TemporaryDirectory

from playwright.sync_api import expect, sync_playwright

from check_panel import command, read_store, snapshot
from check_workspace import host


def write_pdf(path):
    stream = """0.12 0.24 0.31 rg
36 459 336 2 re f
BT
/F1 10 Tf
36 475 Td
(FIELD NOTES     /     01) Tj
/F1 22 Tf
0 -53 Td
(Reading the shoreline) Tj
/F1 14 Tf
0 -48 Td
(Evidence survives changes in scale.) Tj
0 -28 Td
(Observations connect the two views.) Tj
0 -28 Td
(Each mark has a place on the page.) Tj
ET
"""
    objects = [
        "<< /Type /Catalog /Pages 2 0 R >>",
        "<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
        "<< /Type /Page /Parent 2 0 R /MediaBox [0 0 408 520] "
        "/Resources << /Font << /F1 4 0 R >> >> /Contents 5 0 R >>",
        "<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>",
        f"<< /Length {len(stream)} >>\nstream\n{stream}endstream",
    ]
    pdf = "%PDF-1.4\n"
    xref = "0000000000 65535 f \n"
    for index, body in enumerate(objects, 1):
        xref += f"{len(pdf):010} 00000 n \n"
        pdf += f"{index} 0 obj\n{body}\nendobj\n"
    size = len(objects) + 1
    pdf += f"xref\n0 {size}\n{xref}trailer\n<< /Size {size} /Root 1 0 R >>\nstartxref\n{len(pdf)}\n%%EOF\n"
    path.write_bytes(pdf.encode("ascii"))


def capture(page, name):
    if folder := os.environ.get("SIDEREAD_TEST_SHOTS"):
        path = Path(folder) / f"pdf-{name}.png"
        path.parent.mkdir(parents=True, exist_ok=True)
        page.screenshot(path=str(path))
        print(path)


def open_pdf(page, path):
    result = page.evaluate("""async pdfPath => {
        const host = window.__sidereadHarness
        await host.ready
        return host.openTarget({pdfPath})
    }""", str(path))
    expect(page.frame_locator("#sideread-frame").get_by_test_id("reader-pdf-mode")).to_be_visible()
    return result["structuredContent"]["targetDocId"]


def exercise(page, path):
    doc_id = open_pdf(page, path)
    pane = page.frame_locator("#sideread-frame")
    initial, target = snapshot(page, doc_id)
    assert initial["pdf"] == {"mode": "page", "zoom": "fit"}, initial
    stage = pane.get_by_test_id("pdf-stage")
    expect(stage.locator(".pdf-page-img")).to_be_visible()
    command(page, target, "workbench", open=False)

    def switch(mode, **settings):
        state = {"mode": mode, **settings}
        result = command(page, target, "pdf", **state)
        assert result["pdf"] == state, result
        assert snapshot(page, doc_id)[0]["pdf"] == state
        expect(pane.locator(f'[data-pdf-mode="{mode}"]')).to_have_attribute("aria-checked", "true")
        persisted = page.evaluate("""async docId => {
            const result = await window.__sidereadHarness.callTool('sideread_app_open_book', {docId})
            return result.structuredContent.readerState.pdfMode
        }""", doc_id)
        assert persisted == mode, persisted
        if mode == "page":
            expect(stage.locator(".pdf-page-img")).to_be_visible()
            expect(pane.locator(f'[data-pdf-zoom="{settings["zoom"]}"]')).to_have_attribute("aria-checked", "true")
        else:
            expect(stage).to_have_count(0)

    switch("page", zoom="130")
    width = stage.bounding_box()["width"]
    pane.locator('[data-pdf-zoom="130"]').press("ArrowRight")
    expect(pane.locator('[data-pdf-zoom="160"]')).to_be_focused()
    assert stage.bounding_box()["width"] > width
    assert snapshot(page, doc_id)[0]["pdf"]["zoom"] == "160"
    switch("page", zoom="130")
    capture(page, "zoom")
    line = stage.locator(".pdf-text-line").filter(has_text="Evidence").first
    expect(line).to_be_visible()
    # Drag across the printed word, independent of the invisible text layer.
    # The fixture draws "Evidence" in 14 pt Helvetica at x=36, baseline y=374.
    # Its advance is 4.113 em. Drag inside the visible ink.
    box = stage.bounding_box()
    scale = box["width"] / 408
    y = box["y"] + (520 - 374 - 5) * box["height"] / 520
    page.mouse.move(box["x"] + 38 * scale, y)
    page.mouse.down()
    page.mouse.move(box["x"] + (36 + 4.113 * 14 - 1) * scale, y, steps=10)
    page.mouse.up()
    selected = stage.evaluate("s => s.ownerDocument.getSelection().toString()")
    assert selected.strip() == "Evidence", selected
    toolbar = pane.locator(".sel-toolbar")
    expect(toolbar).to_be_visible()
    capture(page, "selection")
    toolbar.locator("[data-color=sky]").click()
    expect(toolbar).to_be_hidden()
    cards, _ = read_store(page, doc_id)
    assert len(cards) == 1 and cards[0]["color"] == "sky", cards
    anchor = cards[0]["anchors"][0]
    assert anchor["quote"]["exact"].strip() == "Evidence" and anchor["pageIndex"] == 0, anchor
    assert anchor["docId"] == doc_id and anchor["chapterHref"] == initial["href"]

    switch("flow")
    expect(pane.get_by_test_id("reader-prose")).to_contain_text("Observations")
    prose = pane.get_by_test_id("reader-prose")
    assert prose.evaluate("""() =>
        Array.from(CSS.highlights.get('sr-hl-sky'), range => range.toString()).includes('Evidence')
    """)
    command(page, target, "delete", cardId=cards[0]["id"], confirm=True)
    assert not read_store(page, doc_id)[0]
    assert prose.evaluate("() => !CSS.highlights.get('sr-hl-sky')?.size")
    command(page, target, "undo")
    assert read_store(page, doc_id)[0][0]["anchors"][0] == anchor
    assert prose.evaluate("""() =>
        Array.from(CSS.highlights.get('sr-hl-sky'), range => range.toString()).includes('Evidence')
    """)
    point = prose.evaluate("""element => {
      const walker = document.createTreeWalker(element, NodeFilter.SHOW_TEXT)
      while (walker.nextNode()) {
        const text = walker.currentNode
        const start = text.data.indexOf('Observations')
        if (start < 0) continue
        const word = document.createRange()
        word.setStart(text, start)
        word.setEnd(text, start + 'Observations'.length)
        const rect = word.getBoundingClientRect()
        return [rect.x + rect.width / 2, rect.y + rect.height / 2]
      }
    }""")
    page.mouse.dblclick(*point)
    expect(toolbar).to_be_visible()
    toolbar.locator("[data-color=rose]").click()
    expect(toolbar).to_be_hidden()
    cards, _ = read_store(page, doc_id)
    assert {c["color"]: c["anchors"][0]["quote"]["exact"].strip() for c in cards} == {
        "sky": "Evidence", "rose": "Observations"
    }, cards
    capture(page, "flow")
    command(page, target, "pdf", mode="flow", zoom="100", ok=False)
    switch("page", zoom="100")
    capture(page, "restored")
    switch("flow")
    page.reload()
    assert open_pdf(page, path) == doc_id
    fresh, _ = snapshot(page, doc_id)
    assert fresh["pdf"] == {"mode": "flow"} and {c["id"] for c in fresh["cards"]} == {c["id"] for c in cards}, fresh
    assert read_store(page, doc_id)[0] == cards
    expect(pane.locator(".error-banner")).to_be_hidden()


def main():
    with TemporaryDirectory() as folder, host() as url, sync_playwright() as pw:
        path = Path(folder) / "Field Notes.pdf"
        write_pdf(path)
        browser = pw.chromium.launch(executable_path=os.environ.get("CHROMIUM_PATH"))
        try:
            page = browser.new_page(viewport={"width": 980, "height": 800})
            errors = []
            page.on("pageerror", lambda error: errors.append(str(error)))
            page.goto(url)
            exercise(page, path)
            assert not errors, errors
        finally:
            browser.close()
    print("SideRead PDF controls and Go readback passed")


if __name__ == "__main__":
    main()
