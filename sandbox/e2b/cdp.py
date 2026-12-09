#!/usr/bin/env python3
"""One-shot CDP action runner executed inside the E2B desktop sandbox.

The Go control plane writes a JSON request to a temp file, runs this script via
envd, and reads the JSON response. Chrome stays bound to 127.0.0.1:9222 and is
never exposed through the sandbox public URL.
"""
import json
import sys
import time
import urllib.request
import websocket


def main():
    req = json.load(open(sys.argv[1], "r", encoding="utf-8"))
    actions = req.get("actions") or []
    targets = json.load(urllib.request.urlopen("http://127.0.0.1:9222/json/list", timeout=5))
    page = next((t for t in targets if t.get("type") == "page"), None)
    if page is None:
        print(json.dumps({"results": [{"ok": False, "error": "no Chrome page target"}]}))
        return 0
    ws = websocket.create_connection(page["webSocketDebuggerUrl"], timeout=30)
    seq = 0

    def call(method, params=None):
        nonlocal seq
        seq += 1
        ws.send(json.dumps({"id": seq, "method": method, "params": params or {}}))
        while True:
            msg = json.loads(ws.recv())
            if msg.get("id") == seq:
                if "error" in msg:
                    raise RuntimeError(msg["error"].get("message", "CDP error"))
                return msg.get("result", {})

    def evaluate(expr, await_promise=False):
        result = call("Runtime.evaluate", {
            "expression": expr,
            "returnByValue": True,
            "awaitPromise": await_promise,
        })
        if result.get("exceptionDetails"):
            raise RuntimeError(result["exceptionDetails"].get("text", "JS exception"))
        return result.get("result", {}).get("value")

    results = []
    screenshots = []
    try:
        call("Page.enable")
        for action in actions[:32]:
            kind = str(action.get("type", "")).lower()
            item = {"type": kind, "ok": True}
            try:
                if kind == "navigate":
                    call("Page.navigate", {"url": action.get("url", "")})
                    time.sleep(2)
                elif kind == "wait":
                    selector = action.get("selector", "")
                    deadline = time.time() + min(int(action.get("timeout_ms") or 5000), 15000) / 1000.0
                    while time.time() < deadline:
                        if evaluate("!!document.querySelector(" + json.dumps(selector) + ")"):
                            break
                        time.sleep(0.2)
                    else:
                        raise RuntimeError("selector did not appear")
                elif kind == "click":
                    selector = action.get("selector", "")
                    if not evaluate("!!document.querySelector(" + json.dumps(selector) + ")"):
                        raise RuntimeError("selector not found")
                    evaluate("document.querySelector(" + json.dumps(selector) + ").click()")
                elif kind == "type":
                    selector = action.get("selector", "")
                    text = action.get("text", "")
                    expr = """
                    (() => {
                      const el = document.querySelector(%s);
                      if (!el) return false;
                      el.focus();
                      const proto = el instanceof HTMLTextAreaElement ? HTMLTextAreaElement.prototype : HTMLInputElement.prototype;
                      const setter = Object.getOwnPropertyDescriptor(proto, 'value')?.set;
                      if (setter) setter.call(el, %s); else el.value = %s;
                      el.dispatchEvent(new Event('input', {bubbles: true}));
                      el.dispatchEvent(new Event('change', {bubbles: true}));
                      if (%s) { const form = el.form; if (form) form.requestSubmit(); else el.dispatchEvent(new KeyboardEvent('keydown', {key:'Enter', bubbles:true})); }
                      return true;
                    })()
                    """ % (json.dumps(selector), json.dumps(text), json.dumps(text), "true" if action.get("submit") else "false")
                    if not evaluate(expr):
                        raise RuntimeError("selector not found")
                elif kind == "extract":
                    fmt = action.get("format") or "text"
                    if fmt == "html":
                        item["output"] = evaluate("document.documentElement.outerHTML") or ""
                    else:
                        item["output"] = evaluate("document.body ? document.body.innerText : ''") or ""
                elif kind == "evaluate":
                    item["output"] = evaluate("(" + action.get("expression", "") + ")")
                elif kind == "screenshot":
                    shot = call("Page.captureScreenshot", {"format": "png"})
                    import base64
                    path = "/home/user/browser-%d.png" % int(time.time() * 1000)
                    with open(path, "wb") as fh:
                        fh.write(base64.b64decode(shot.get("data", "")))
                    screenshots.append(path)
                elif kind == "reload":
                    call("Page.reload")
                    time.sleep(2)
                elif kind in ("back", "forward"):
                    hist = call("Page.getNavigationHistory")
                    idx = int(hist.get("currentIndex", 0)) + (-1 if kind == "back" else 1)
                    entries = hist.get("entries", [])
                    if idx < 0 or idx >= len(entries):
                        raise RuntimeError("no history entry")
                    call("Page.navigateToHistoryEntry", {"entryId": entries[idx]["id"]})
                    time.sleep(1)
                else:
                    raise RuntimeError("unsupported action")
            except Exception as exc:
                item["ok"] = False
                item["error"] = str(exc)
            results.append(item)
    finally:
        try:
            ws.close()
        except Exception:
            pass
    print(json.dumps({"results": results, "screenshot_paths": screenshots}))
    return 0


if __name__ == "__main__":
    sys.exit(main())
