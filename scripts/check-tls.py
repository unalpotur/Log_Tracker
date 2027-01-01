"""Smoke-test a built Linux package using a disposable local TLS identity."""
import configparser
import contextlib
import hashlib
import http.cookiejar
import json
import os
from pathlib import Path
import secrets
import socket
import sqlite3
import ssl
import subprocess
import sys
import tempfile
import time
import urllib.error
import urllib.request


def check_daily_backup(binary_dir, root, db):
    # Simulate the directory alias created by systemd for DynamicUser.
    unit = configparser.ConfigParser(interpolation=None)
    unit.read(Path(__file__).resolve().parents[1] / "deploy/logscope-backup.service")
    service = unit["Service"]
    assert service["WorkingDirectory"] == "/var/lib/logscope-backups"
    args = service["ExecStart"].split()
    assert args[1:] == ["-db", "/var/lib/logscope/logscope.db", "-backup", ".", "-keep-backups", "7"]
    private = root / "private-backups"
    private.mkdir(mode=0o700)
    alias = root / "logscope-backups"
    alias.symlink_to(private, target_is_directory=True)
    subprocess.run([binary_dir / "logscope-server", "-db", db, *args[3:]],
                   cwd=alias, check=True, timeout=20)
    assert (alias / ".logscope-status").read_text() == "verified"
    snapshot, = alias.glob("daily-*.db")
    with contextlib.closing(sqlite3.connect(snapshot)) as saved:
        assert saved.execute("PRAGMA integrity_check").fetchone() == ("ok",)
        assert saved.execute("SELECT count(*) FROM agents").fetchone() == (2,)


def check(binary_dir, root):
    cert = root / "local.pem"
    key = root / "key.pem"
    db = root / "central.db"
    def issue():
        subprocess.run(
            ["openssl", "req", "-x509", "-newkey", "rsa:2048", "-nodes",
             "-keyout", key, "-out", cert, "-days", "1", "-subj", "/CN=localhost",
             "-addext", "subjectAltName=IP:127.0.0.1"],
            check=True, stderr=subprocess.PIPE,
        )

    issue()
    password = secrets.token_urlsafe(32)
    member_password = secrets.token_urlsafe(32)
    jar = http.cookiejar.CookieJar()
    def new_client():
        return urllib.request.build_opener(
            urllib.request.ProxyHandler({}),
            urllib.request.HTTPSHandler(context=ssl.create_default_context(cafile=str(cert))),
            urllib.request.HTTPCookieProcessor(jar),
        )

    client = new_client()
    with socket.socket() as listener:
        listener.bind(("127.0.0.1", 0))
        addr = "127.0.0.1:" + str(listener.getsockname()[1])
    base = "https://" + addr

    def request(path, data=None, method=None):
        payload = json.dumps(data).encode() if data is not None else None
        req = urllib.request.Request(base + path, data=payload, method=method,
                                     headers={"Content-Type": "application/json"})
        with client.open(req, timeout=5) as result:
            return json.load(result)

    @contextlib.contextmanager
    def running():
        server = subprocess.Popen(
            [binary_dir / "logscope-server", "-addr", addr, "-tls-cert", cert,
             "-tls-key", key, "-db", db], cwd=root,
            env=dict(os.environ, LOGSCOPE_PASSWORD=password),
        )
        try:
            for _ in range(50):
                if server.poll() is not None:
                    raise RuntimeError("Server stopped unexpectedly")
                try:
                    if request("/healthz")["ok"]:
                        break
                except urllib.error.URLError:
                    time.sleep(0.1)
            else:
                raise TimeoutError("Local server did not respond")
            try:
                request("/api/v1/overview")
            except urllib.error.HTTPError as error:
                assert error.code == 401
            else:
                raise AssertionError("Anonymous or stale cookie accepted")
            request("/api/v1/login", {"password": password})
            yield
        finally:
            server.terminate()
            server.wait(timeout=8)

    with running():
        if os.getenv("CHECK_TLS_ROTATION") == "1":
            issue()
            # The new trust store accepts only the replacement certificate.
            # A new handshake must retain our authenticated session.
            client = new_client()
            deadline = time.monotonic() + 15
            while True:
                try:
                    request("/api/v1/session")
                    print("TLS rotation kept the session")
                    break
                except urllib.error.URLError as exc:
                    if not isinstance(exc.reason, ssl.SSLCertVerificationError) or time.monotonic() >= deadline:
                        raise
                    time.sleep(0.4)
        settings = request("/api/v1/protection")
        assert not settings["retention"]["automatic"] and settings["masking"]["credentials"]
        masked = request("/api/v1/protection/mask-preview", {
            "masking": settings["masking"], "message": "ERROR token=sample-only",
        })
        assert masked == {"changed": True, "message": "ERROR token=***"}
        preview = request("/api/v1/protection/preview", {"days": 1})
        assert preview["count"] == 0 and preview["ticket"]
        agent = request("/api/v1/agents", {"name": "tls-pilot"})
        subprocess.run(
            [binary_dir / "logscope-agent", "-once", "-user", "-no-docker",
             "-server", base], check=True, timeout=35,
            env=dict(os.environ, LOGSCOPE_TOKEN=agent["token"], SSL_CERT_FILE=str(cert),
                     LOGSCOPE_QUEUE_DIR=str(root / "queue")),
        )
        actual = request("/api/v1/overview")["agents"][0]
        assert actual["online"] and actual["services"] > 0 and actual["dockers"] == 0
        assert actual["tracked"] == 0 and not actual["issue"]
        assert actual["queue"]["limit"] == 128 << 20 and actual["queue"]["bytes"] == 0
        assert actual["queue"]["reportedAt"] > 0 and not actual["queue"]["full"]
        for name in ("queue.db", "queue.key"):
            assert (root / "queue" / name).stat().st_mode & 0o777 == 0o600
        maintenance = request(f"/api/v1/agents/{agent['id']}/maintenance")
        assert maintenance["synced"] and not maintenance["removedAt"] and not maintenance["jobs"]
        assert maintenance["docker"] is False
        assert maintenance["nvidia"] == Path("/dev/nvidiactl").exists()
        assert maintenance["build"] == maintenance["bundle"] == hashlib.sha256(
            (binary_dir / "logscope-agent").read_bytes()
        ).hexdigest()
        sample = actual["metrics"]
        assert 0 <= sample["cpuPercent"] <= 100
        assert sample["memory"]["total"] > 0 and sample["disks"][0]["mount"] == "/"
        assert sample["gpuStatus"] in ("ok", "unsupported", "unavailable")
        if sample["gpuStatus"] == "ok":
            assert sample["gpus"] and not sample.get("gpuReason")
            driver = sample["gpuDriver"]
            assert driver["reader"] in ("nvml", "nvidia-smi")
            if driver.get("running"):
                mismatch = any(driver.get(key) and driver[key] != driver["running"]
                               for key in ("installed", "library"))
                assert bool(sample.get("gpuMaintenance")) == mismatch
            print("GPU probe OK", [gpu["name"] for gpu in sample["gpus"]], driver)
        else:
            assert sample["gpuReason"] and not sample["gpus"]
            print("GPU diagnostic", sample["gpuReason"])
        assert request("/api/v1/session")["role"] == "admin"
        version = request("/api/v1/access")["version"]
        group = request("/api/v1/access/groups", {
            "version": version, "name": "Pilot", "agentIds": [agent["id"]],
        })
        request("/api/v1/access/users", {
            "version": group["version"], "username": "pilot.reader", "role": "viewer",
            "password": member_password, "enabled": True, "groupIds": [group["id"]],
        })
        request("/api/v1/agents", {"name": "private"})
        routes = [{"scope": "group", "groupId": group["id"], "types": ["gpu_driver"]}]
        saved = request("/api/v1/notifications/webhook/routing", {
            "version": 1, "mode": "filtered", "rules": routes,
        }, "PUT")
        window = request("/api/v1/maintenance-windows", {
            "agentId": agent["id"], "sourceId": 0, "starts": 0, "durationMinutes": 30,
            "note": "pilot-private-note",
        })
    with running():
        # Live filesystem usage and WAL size change during the pilot.
        restored = request("/api/v1/protection")
        for current in (settings, restored):
            usage = current.pop("storage")
            assert 0 <= usage["available"] <= usage["total"] and usage["database"] > 0
        assert restored == settings
        assert len(request("/api/v1/overview")["agents"]) == 2
        schedule = request("/api/v1/maintenance-windows")
        assert schedule["windows"][0]["id"] == window["id"]
        assert schedule["windows"][0]["ends"] == window["ends"] > schedule["now"]
        channel = next(item for item in request("/api/v1/notifications")["channels"] if item["kind"] == "webhook")
        assert channel["routing"] == {"version": saved["version"], "mode": "filtered", "rules": routes}
        result = request("/api/v1/notification-routing/preview", {"agentId": agent["id"], "type": "gpu_driver"})
        assert result["pauseUntil"] == window["ends"]
        assert any(row["kind"] == "webhook" and row["matched"] and not row["configured"] for row in result["channels"])
        audit = request("/api/v1/audit")
        changes = [event for event in audit["rows"] if event["action"].startswith("access.")]
        assert [event["action"] for event in changes] == ["access.user_create", "access.group_create"]
        assert changes[0]["target"] == "pilot.reader" and changes[0]["username"] == "admin"
        assert changes[0]["outcome"] == "success" and changes[0]["ip"] == "127.0.0.1"
        for private in (member_password, password, agent["token"], preview["ticket"], "pilot-private-note"):
            assert private not in json.dumps(audit)
        request("/api/v1/login", {"username": "pilot.reader", "password": member_password})
        assert any(c.name == "logscope" and c.secure and c.has_nonstandard_attr("HttpOnly") for c in jar)
        summary = request("/api/v1/overview")
        assert summary["user"]["role"] == "viewer" and len(summary["agents"]) == 1
        assert summary["agents"][0]["id"] == agent["id"] and summary["agents"][0]["group"] == "Pilot"
        assert summary["agents"][0]["pauseUntil"] == window["ends"]
        assert "pilot-private-note" not in json.dumps(summary)
        for path in ("/api/v1/access", "/api/v1/audit", "/api/v1/maintenance-windows",
                     "/api/v1/notification-routing/targets"):
            try:
                request(path)
            except urllib.error.HTTPError as error:
                assert error.code == 403
            else:
                raise AssertionError("Viewer opened " + path)
        metrics = request(f"/api/v1/agents/{agent['id']}/metrics?hours=24")
        assert metrics["samples"] == [sample]
        check_daily_backup(binary_dir, root, db)
        with contextlib.closing(sqlite3.connect(db)) as original:
            with contextlib.closing(sqlite3.connect(root / "backup.db")) as copy:
                original.backup(copy)
                assert copy.execute("PRAGMA integrity_check").fetchone()[0] == "ok"
                assert copy.execute("SELECT name FROM agents WHERE id=?", (agent["id"],)).fetchone()[0] == "tls-pilot"
                assert not copy.execute("PRAGMA foreign_key_check").fetchall()
                assert copy.execute("SELECT count(*) FROM user_groups").fetchone()[0] == 1
                assert copy.execute(
                    "SELECT count(*) FROM audit_events WHERE action='access.denied' AND role='viewer' AND status=403"
                ).fetchone()[0] == 4
                assert copy.execute("SELECT ends FROM maintenance_windows").fetchone()[0] == window["ends"]
                assert copy.execute("SELECT group_id FROM notification_routes WHERE kind='webhook'").fetchone()[0] == group["id"]
    print("HTTPS, scoped accounts, notification routing, maintenance windows, audit history, data protection, agent registration, local queue, metrics, session expiry, restart and SQLite backup OK")


if __name__ == "__main__":
    with tempfile.TemporaryDirectory(prefix="logscope-test-") as tmp:
        check(Path(sys.argv[1] if len(sys.argv) > 1 else "bin").resolve(), Path(tmp))
