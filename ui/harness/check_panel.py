"""Check host-to-panel commands against the bundled reader and its real Go store."""

import json
import os
import re
import time
from pathlib import Path
from tempfile import TemporaryDirectory
from uuid import uuid4

from playwright.sync_api import expect, sync_playwright

from check_workspace import host


def open_book(page, book):
    result = page.evaluate("""async path => {
      const host = window.__sidereadHarness
      await host.ready
      return host.openTarget({markdownPath: path})
    }""", str(book))
    pane = page.frame_locator("#sideread-frame")
    expect(pane.get_by_test_id("reader-prose")).to_contain_text(book.stem)
    return result["structuredContent"]["targetDocId"]


def read_store(page, doc_id):
    def call(method):
        result = page.evaluate("""([method, docId]) =>
            window.__sidereadHarness.callTool('sideread_app_' + method, {docId})
        """, [method, doc_id])
        assert not result.get("isError"), result
        return result["structuredContent"]

    cards = call("list_cards")
    assert not cards.get("hasMore"), cards
    return cards["cards"], call("open_book")["readerState"]["groups"]


def command(page, target, action, *, command_id=None, ok=True, confirm=None, **fields):
    args = {
        **target,
        "commandId": command_id or str(uuid4()),
        "command": {"action": action, **fields},
    }
    # Leave the request pending while Chromium interacts with the reader's own dialog.
    page.evaluate("""args => {
        window.panelReply = window.__sidereadHarness.requestPanel('tools/call', {
          name: 'sideread_panel', arguments: args
        })
    }""", args)
    if confirm is not None:
        pane = page.frame_locator("#sideread-frame")
        button = pane.get_by_role("button", name="确认删除" if confirm else "取消", exact=True)
        expect(button).to_be_visible()
        cards, _ = read_store(page, target["docId"])
        assert cards and (action == "undo" or fields["cardId"] in {card["id"] for card in cards}), "deleted before confirmation"
        button.click()
        expect(button).to_be_hidden()
    result = page.evaluate("() => window.panelReply")
    reply = json.loads(result["content"][0]["text"])
    assert reply["ok"] is ok, (action, reply)
    if not ok:
        assert reply.get("error"), reply
    return reply


def snapshot(page, doc_id):
    reply = command(page, {}, "snapshot")
    assert reply["docId"] == doc_id and reply["panelId"], reply
    return reply, {"docId": doc_id, "panelId": reply["panelId"]}


def exercise(page, url, book, other):
    page.goto(url)
    doc_id = open_book(page, book)
    tools = page.evaluate("() => window.__sidereadHarness.requestPanel('tools/list')")
    assert "sideread_panel" in {tool["name"] for tool in tools["tools"]}, tools
    pane = page.frame_locator("#sideread-frame")
    initial, target = snapshot(page, doc_id)
    assert initial["undoDepth"] == 0 and not initial["cards"] and not initial["groups"]
    second = page.context.new_page()
    second.goto(url)
    other_id = open_book(second, other)
    _, second_target = snapshot(second, other_id)
    command(second, second_target, "create", title="乙书卡片")
    command(page, second_target, "undo", ok=False)
    assert len(read_store(second, other_id)[0]) == 1
    command(second, second_target, "undo", confirm=True)
    second.close()
    wrong = {**target, "panelId": str(uuid4())}
    command(page, wrong, "create", title="错面板", ok=False)
    assert read_store(page, doc_id) == ([], [])

    assert command(page, target, "drawer", tab="highlights")["drawer"] == "highlights"
    assert command(page, target, "search", query="正文")["shownQuery"] == "正文"
    expect(pane.locator("[data-result]").first).to_be_visible()
    command(page, target, "drawer", tab="closed")
    command(page, target, "navigate", href=initial["href"])
    pair_button = pane.locator("[data-workspace-pair]")
    pair_button.click()
    expect(pair_button).to_have_text("已配对")
    text = page.evaluate("""() => window.__sidereadHarness.events.filter(e =>
        e.type === 'ui/update-model-context').at(-1).params.content.at(-1).text""")
    pairing = json.loads(re.search(r"\{.*?\}", text).group())
    assert pairing["docId"] == doc_id
    params = {**pairing, "action": "workspace", "commandId": str(uuid4())}

    def send(args):
        result = page.evaluate("p => window.__sidereadHarness.callTool('sideread_act', p)", args)
        assert not result.get("isError"), result
        return result["structuredContent"]

    request = {**params, "command": json.dumps({"action": "workbench", "open": True, "role": "excerpt"})}
    assert send(request)["status"] == "pending"
    for _ in range(35):
        receipt = send(params)
        if receipt["status"] != "pending":
            break
        time.sleep(0.1)
    assert receipt["status"] == "completed" and send(request) == receipt, receipt
    assert json.loads(receipt["result"])["workbench"]["role"] == "excerpt"
    pair_button.click()
    expect(pair_button).to_have_text("配对")
    command(page, target, "group", title="后组")
    command(page, target, "group", title="前组", position=1)
    assert [g["title"] for g in read_store(page, doc_id)[1]] == ["前组", "后组"]
    command(page, target, "undo")
    command(page, target, "undo")
    assert read_store(page, doc_id) == ([], [])
    first_id = str(uuid4())
    for _ in range(2):
        command(page, target, "create", command_id=first_id, title="甲")
    saved, _ = read_store(page, doc_id)
    assert [card["title"] for card in saved] == ["甲"], saved
    assert snapshot(page, doc_id)[0]["undoDepth"] == 1
    for title in ("乙", "丙"):
        command(page, target, "create", title=title)

    filtered = command(page, target, "workbench", open=True, role="excerpt")["workbench"]
    assert filtered["open"] and filtered["role"] == "excerpt", filtered
    assert filtered["visibleCount"] == 0 and filtered["totalCount"] == 3, filtered
    bench = pane.get_by_test_id("workbench-pane")
    expect(bench).to_be_visible()
    expect(bench.locator(".wb-card:visible")).to_have_count(0)
    command(page, target, "workbench", open=True, role="all")
    expect(bench.locator(".wb-card:visible")).to_have_count(3)

    first = saved[0]["id"]
    command(page, target, "edit", cardId=first, title="甲修订", body="保留正文")
    expect(bench.locator(f'[data-card-id="{first}"] .wb-title-input')).to_have_value("甲修订")
    saved, groups = read_store(page, doc_id)
    assert not groups and [c["title"] for c in saved] == ["甲修订", "乙", "丙"], saved
    assert saved[0]["bodyMarkdown"] == "保留正文"
    ids = [c["id"] for c in saved]
    moved = command(page, target, "move", cardIds=ids, newGroup="证据")
    cards, groups = read_store(page, doc_id)
    assert [g["title"] for g in groups] == ["证据"], groups
    group_id = groups[0]["id"]
    assert [c["id"] for c in cards] == ids and all(c["groupId"] == group_id for c in cards)
    assert {c["groupId"] for c in moved["cards"]} == {group_id}
    expect(bench.locator(".wb-group .wb-card")).to_have_count(3)
    undone = command(page, target, "undo")
    assert undone["undoDepth"] == moved["undoDepth"] - 1 and not undone["groups"]
    cards, groups = read_store(page, doc_id)
    assert not groups and all(not c.get("groupId") for c in cards)
    assert [(c["id"], c["sortOrder"]) for c in cards] == [(c["id"], c["sortOrder"]) for c in saved]
    expect(bench.locator("[data-wb-ungrouped-list] .wb-card")).to_have_count(3)

    command(page, target, "delete", cardId=first, confirm=False, ok=False)
    assert read_store(page, doc_id) == (cards, [])
    assert snapshot(page, doc_id)[0]["undoDepth"] == undone["undoDepth"]
    command(page, target, "delete", cardId=first, confirm=True)
    assert [c["id"] for c in read_store(page, doc_id)[0]] == ids[1:]
    expect(bench.locator(".wb-card:visible")).to_have_count(2)
    command(page, target, "undo")
    restored, groups = read_store(page, doc_id)
    assert [c["id"] for c in restored] == ids and restored[0]["bodyMarkdown"] == "保留正文"
    assert not groups
    expect(bench.locator(".wb-card:visible")).to_have_count(3)

    other_id = open_book(page, other)
    _, other_target = snapshot(page, other_id)
    command(page, {**other_target, "docId": doc_id}, "create", title="错文档", ok=False)
    assert read_store(page, other_id) == ([], [])
    command(page, other_target, "undo", ok=False)
    assert open_book(page, book) == doc_id
    returned, same = snapshot(page, doc_id)
    assert same == target and returned["undoDepth"] == undone["undoDepth"]
    command(page, same, "move", cardIds=ids, newGroup="可撤销的分组")
    assert open_book(page, other) == other_id
    assert open_book(page, book) == doc_id
    bench.locator(f'[data-card-id="{first}"] .wb-title-input').fill("人工修订")
    command(page, same, "undo")
    restored, groups = read_store(page, doc_id)
    assert not groups and restored[0]["title"] == "人工修订", restored
    command(page, same, "undo", ok=False)
    page.reload()
    assert open_book(page, book) == doc_id
    reloaded, fresh = snapshot(page, doc_id)
    assert fresh["panelId"] != target["panelId"] and reloaded["undoDepth"] == 0
    assert {c["id"] for c in reloaded["cards"]} == set(ids)
    command(page, target, "edit", cardId=first, title="过期面板", ok=False)
    command(page, fresh, "undo", ok=False)
    assert read_store(page, doc_id) == (restored, [])
    expect(pane.locator(".error-banner")).to_be_hidden()


def main():
    with TemporaryDirectory() as folder, host("--workspace-test") as url, sync_playwright() as pw:
        book, other = (Path(folder) / name for name in ("证据整理.md", "另一份材料.md"))
        for path in (book, other):
            path.write_text(f"# {path.stem}\n\n{path.stem}的正文。\n", encoding="utf8")
        browser = pw.chromium.launch(executable_path=os.environ.get("CHROMIUM_PATH"))
        try:
            page = browser.new_context(viewport={"width": 1050, "height": 780}).new_page()
            errors = []
            page.on("pageerror", lambda error: errors.append(str(error)))
            exercise(page, url, book, other)
            assert not errors, errors
        finally:
            browser.close()
    print("SideRead panel commands and Go readback passed")


if __name__ == "__main__":
    main()
