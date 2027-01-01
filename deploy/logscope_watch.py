#!/usr/bin/env python3
"""Run once per minute outside the Logscope host. Uses the standard library."""
import http.client
import json
import os
from pathlib import Path
import ssl
import sys
import urllib.parse
import urllib.request


class NoRedirect(urllib.request.HTTPRedirectHandler):
    def redirect_request(self, *args, **kwargs):
        return None


def request(url, payload=None, ca=None):
    parts = urllib.parse.urlsplit(url)
    if parts.scheme != "https" or not parts.hostname or parts.username or parts.fragment:
        raise ValueError("HTTPS gerekli")
    transport = urllib.request.HTTPSHandler(context=ssl.create_default_context(cafile=ca))
    client = urllib.request.build_opener(NoRedirect(), transport)
    req = urllib.request.Request(url)
    if payload:
        req.add_header("Content-Type", "application/json")
        req.data = json.dumps(payload).encode("utf-8")
    with client.open(req, timeout=8) as res:
        if payload:
            return 200 <= res.status < 300
        return res.status == 200 and json.loads(res.read(4096)).get("ok") is True


def check(state, probe, notify):
    old = json.loads(state.read_text()) if state.exists() else {"failures": 0, "down": False}
    try:
        healthy = probe()
    except (OSError, ValueError, AttributeError, http.client.HTTPException):
        healthy = False
    old["failures"] = 0 if healthy else min(old["failures"] + 1, 3)
    down = old["failures"] >= 3
    if old["down"] != down:
        if not notify("down" if down else "recovered"):
            raise RuntimeError("delivery failed")
        old["down"] = down
    tmp = state.with_suffix(".tmp")
    tmp.write_text(json.dumps(old))
    tmp.replace(state)
    return healthy


def payload(event):
    text = {
        "down": "Logscope merkezi üç denemede de yanıt vermedi.",
        "recovered": "Logscope merkezi yeniden erişilebilir.",
    }[event]
    return {"service": "logscope", "event": event, "text": text, "content": text}


def main():
    os.umask(0o077)
    endpoint = os.environ["LOGSCOPE_WATCH_URL"].rstrip("/") + "/healthz"
    hook = os.environ["LOGSCOPE_WATCH_WEBHOOK"]
    state = Path(os.environ.get("STATE_DIRECTORY", "/var/lib/logscope-watch")) / "state.json"
    ok = check(state, lambda: request(endpoint, ca=os.getenv("LOGSCOPE_WATCH_CA")),
               lambda event: request(hook, payload(event)))
    print("Merkez sağlıklı." if ok else "Merkez yanıt vermedi.")


if __name__ == "__main__":
    try:
        main()
    except Exception:
        # HTTP exception text may contain a secret webhook path.
        sys.exit("İzleyici ayarını, durum dosyasını ve bildirim bağlantısını kontrol edin.")
