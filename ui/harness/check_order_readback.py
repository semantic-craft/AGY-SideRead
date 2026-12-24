"""Exercise workbench input in Chromium and check the corresponding Go records."""

import os
import re
from pathlib import Path
from tempfile import TemporaryDirectory

from playwright.sync_api import expect, sync_playwright

from check_panel import command, open_book, read_store, snapshot
from check_workspace import host


def writes(page):
    return page.evaluate("""() => window.__sidereadHarness.events.filter(event =>
        event.type === 'tools/call' &&
        /^sideread_app_(upsert_card|delete_card|save_reader_state|workspace_batch)/.test(event.params.name)
    ).length""")


def exercise(page, url, book):
    page.goto(url)
    doc_id = open_book(page, book)
    _, target = snapshot(page, doc_id)
    pane = page.frame_locator("#sideread-frame")
    bench = pane.get_by_test_id("workbench-pane")
    for title in "甲乙丙":
        command(page, target, "create", title=title, body=title + "的笔记")
    ids = {card["title"]: card["id"] for card in read_store(page, doc_id)[0]}
    for title, members in [("前", "甲乙"), ("后", "丙")]:
        command(page, target, "move", cardIds=[ids[c] for c in members], newGroup=title)
    command(page, target, "workbench", open=True, role="all")
    group_ids = {g["title"]: g["id"] for g in read_store(page, doc_id)[1]}

    def group(name):
        return bench.locator(f'[data-group-id="{group_ids[name]}"]')

    def card(name):
        return bench.locator(f'.wb-card[data-card-id="{ids[name]}"]')

    def handle(name):
        return card(name).locator(".wb-drag-handle")

    def verify(order, front, back, loose=""):
        rows = bench.locator(".wb-group")
        expect(rows).to_have_count(len(order))
        for index, label in enumerate(order):
            expect(rows.nth(index)).to_have_attribute("data-group-id", group_ids[label])
        expected = {"前": front, "后": back, "": loose}
        for name in [*order, ""]:
            section = group(name) if name else bench.locator("[data-wb-ungrouped-list]")
            rendered = section.locator(".wb-card")
            expect(rendered).to_have_count(len(expected[name]))
            for i, title in enumerate(expected[name]):
                expect(rendered.nth(i)).to_have_attribute("data-card-id", ids[title])
        cards, groups = read_store(page, doc_id)
        assert [g["id"] for g in sorted(groups, key=lambda g: g["sortOrder"])] == [
            group_ids[label] for label in order
        ], groups
        assert len(cards) == 3 and {c["id"] for c in cards} == set(ids.values()), cards
        assert all(c["bodyMarkdown"] == c["title"] + "的笔记" for c in cards)
        for label, titles in expected.items():
            bucket = [c for c in cards if (c.get("groupId") or "") == group_ids.get(label, "")]
            actual = [c["id"] for c in sorted(bucket, key=lambda c: c["sortOrder"])]
            assert actual == [ids[t] for t in titles], (label, titles, bucket)
        expect(pane.locator(".error-banner")).to_be_hidden()

    def keys(name, *sequence):
        handle(name).focus()
        page.keyboard.press("Space")
        expect(card(name)).to_have_class(re.compile(r"\bis-dragging\b"))
        for key in sequence:
            page.keyboard.press(key)
        expect(bench.locator(".is-dragging")).to_have_count(0)
        expect(handle(name)).to_be_focused()

    def drag(name, before, cancel=False):
        start = handle(name).bounding_box()
        end = handle(before).bounding_box()
        page.mouse.move(start["x"] + 4, start["y"] + 5)
        page.mouse.down()
        try:
            page.mouse.move(end["x"] + 5, end["y"] + 4, steps=12)
            expect(card(before)).to_have_class(re.compile(r"\bis-drop-before\b"))
            if cancel:
                page.keyboard.press("Escape")
        finally:
            page.mouse.up()
        expect(bench.locator(".is-dragging, .is-drop-before")).to_have_count(0)

    def drag_group(name, before, cancel=False):
        start = group(name).locator("[data-group-count]").bounding_box()
        end = group(before).locator(".wb-group-head").bounding_box()
        page.mouse.move(start["x"] + start["width"] / 2, start["y"] + start["height"] / 2)
        page.mouse.down()
        try:
            page.mouse.move(end["x"] + 20, end["y"] + 4, steps=14)
            expect(group(before)).to_have_class(re.compile(r"\bis-drop-target\b"))
            if cancel:
                page.keyboard.press("Escape")
        finally:
            page.mouse.up()
        expect(bench.locator(".is-drop-target")).to_have_count(0)

    verify("前后", "甲乙", "丙")
    initial = read_store(page, doc_id)
    count = writes(page)
    keys("甲", "ArrowRight", "Escape")
    drag("乙", "丙", cancel=True)
    verify("前后", "甲乙", "丙")
    assert read_store(page, doc_id) == initial and writes(page) == count

    keys("甲", "ArrowDown", "Space")
    verify("前后", "乙甲", "丙")
    drag("甲", "乙")
    verify("前后", "甲乙", "丙")
    drag("甲", "丙")
    verify("前后", "乙", "甲丙")
    keys("甲", "ArrowLeft", "Enter")
    verify("前后", "甲乙", "丙")

    select = card("乙").locator(".wb-group-select")
    select.focus()
    select.select_option(group_ids["后"])
    verify("前后", "甲", "丙乙")
    expect(select).to_be_focused()
    select.select_option(group_ids["前"])
    verify("前后", "甲乙", "丙")
    expect(select).to_be_focused()

    group("后").locator('[data-group-move="-1"]').focus()
    page.keyboard.press("Enter")
    verify("后前", "甲乙", "丙")
    expect(group("后").locator('[data-group-move="1"]')).to_be_focused()
    group("后").locator('[data-group-move="1"]').click()
    verify("前后", "甲乙", "丙")

    count = writes(page)
    drag_group("后", "前", cancel=True)
    verify("前后", "甲乙", "丙")
    assert writes(page) == count
    drag_group("后", "前")
    verify("后前", "甲乙", "丙")
    count = writes(page)
    group_handle = group("后").locator("[data-group-count]")
    group_handle.focus()
    for key in ("Escape", "Space"):
        page.keyboard.press("Space")
        page.keyboard.press("ArrowDown")
        expect(group("前")).to_have_class(re.compile(r"\bis-drop-target\b"))
        page.keyboard.press(key)
        expect(bench.locator(".is-drop-target")).to_have_count(0)
        verify("后前" if key == "Escape" else "前后", "甲乙", "丙")
        expect(group_handle).to_be_focused()
        if key == "Escape":
            assert writes(page) == count

    group("前").locator("[data-group-dissolve]").click()
    verify("后", "", "丙", "甲乙")

    page.reload()
    assert open_book(page, book) == doc_id
    verify("后", "", "丙", "甲乙")


def main():
    with TemporaryDirectory() as folder, host("--workspace-test") as url, sync_playwright() as pw:
        book = Path(folder) / "编排回读.md"
        book.write_text("# 编排回读\n\n正文。\n", encoding="utf8")
        browser = pw.chromium.launch(executable_path=os.environ.get("CHROMIUM_PATH"))
        try:
            page = browser.new_page(viewport={"width": 1200, "height": 1200})
            errors = []
            page.on("pageerror", lambda error: errors.append(str(error)))
            exercise(page, url, book)
            assert not errors, errors
        finally:
            browser.close()
    print("Workbench ordering and Go readback passed")


if __name__ == "__main__":
    main()
