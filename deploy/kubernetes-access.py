#!/usr/bin/python3
"""Single-namespace kubeadm access. Invoked only by the checked SSH bundle
or by the local, root-owned token renewal unit. No SSH data is stored here.
"""
import base64
import grp
import http.client
import json
import os
from pathlib import Path
import re
import secrets
import ssl
import subprocess
import sys
import tempfile
import time
from urllib.parse import urlsplit

ADMIN = Path("/etc/kubernetes/admin.conf")
BASE = Path("/etc/logscope-kube-managed")
RUN = Path("/run/logscope-kube-managed")
UNITS = Path("/etc/systemd/system")
AGENT = "logscope-agent.service"
DROP = UNITS / (AGENT + ".d") / "kubernetes.conf"
REFRESH = UNITS / "logscope-kube-token.service"
TIMER = UNITS / "logscope-kube-token.timer"
CONFIG = BASE / "kubernetes.json"
CA = BASE / "ca.crt"
STATE = BASE / "state.json"
PROGRAM = BASE / "renew.py"
TOKEN = RUN / "token"
COMMAND = f"[Service]\nEnvironment=LOGSCOPE_KUBE_CONFIG={CONFIG}\n"
SERVICE = f"""[Unit]
Description=Refresh the Logscope Kubernetes reader token
Wants=network-online.target
After=network-online.target

[Service]
Type=oneshot
ExecStart=/usr/bin/python3 -I -B {PROGRAM} renew
RuntimeDirectory={RUN.name}
RuntimeDirectoryMode=0755
RuntimeDirectoryPreserve=yes
UMask=0077
TimeoutStartSec=60
NoNewPrivileges=yes
PrivateTmp=yes
PrivateDevices=yes
ProtectSystem=strict
ProtectHome=yes
ProtectKernelTunables=yes
ProtectControlGroups=yes
ProtectKernelModules=yes
RestrictAddressFamilies=AF_UNIX AF_INET AF_INET6
"""
SCHEDULE = """[Unit]
Description=Renew short-lived Logscope Kubernetes access

[Timer]
OnBootSec=20s
OnUnitInactiveSec=10min
AccuracySec=5s

[Install]
WantedBy=timers.target
"""
RBAC = "rbac.authorization.k8s.io"
PATH = "/usr/local/bin:/usr/bin:/bin"


class Failure(Exception):
    def __init__(self, code):
        self.code = code


def require(ok, code=55):
    if not ok:
        raise Failure(code)


def trusted(path):
    for item in [path, *path.parents]:
        stat = item.lstat()
        require(not item.is_symlink() and stat.st_uid == 0 and stat.st_mode & 0o022 == 0)


def write(path, data, readable=False):
    """Publish a complete root-owned file, including on token rotation."""
    with tempfile.NamedTemporaryFile(dir=path.parent, delete=False) as handle:
        try:
            handle.write(data.encode() if isinstance(data, str) else data)
            handle.flush()
            if readable:
                os.fchown(handle.fileno(), 0, grp.getgrnam("logscope-agent").gr_gid)
                os.fchmod(handle.fileno(), 0o640)
            os.replace(handle.name, path)
        finally:
            Path(handle.name).unlink(missing_ok=True)


def run(args, body=None, code=56, timeout=10):
    # Never surface a command's output or environment in SSH errors or journals.
    try:
        result = subprocess.run(args, input=body or b"", capture_output=True, timeout=timeout,
                                env={"PATH": PATH, "HOME": "/root", "LC_ALL": "C"})
    except (OSError, subprocess.TimeoutExpired):
        raise Failure(code) from None
    require(result.returncode == 0, code)
    return result.stdout


def system(*args):
    return run(["/usr/bin/systemctl", *args], timeout=65)


def kubectl(*args, body=None, code=56):
    binary = next((Path(d) / "kubectl" for d in PATH.split(":")
                   if (Path(d) / "kubectl").is_file()), None)
    require(binary is not None and ADMIN.is_file(), 52)
    binary = binary.resolve(strict=True)
    trusted(binary)
    trusted(ADMIN)
    require(ADMIN.stat().st_mode & 0o077 == 0, 52)
    return run([str(binary), "--kubeconfig", str(ADMIN), "--request-timeout=6s", *args],
               json.dumps(body).encode() if body else None, code)


def validate(cluster, ns):
    require(re.fullmatch(r"kube-[1-9][0-9]*", cluster), 45)
    require(re.fullmatch(r"[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?", ns), 45)


def context(ns):
    def view(field):
        return kubectl("config", "view", "--minify", "--flatten", "--raw",
                       "-o", "jsonpath={.clusters[0].cluster." + field + "}", code=52)

    endpoint = view("server").decode().rstrip("/")
    server = urlsplit(endpoint)
    require(server.scheme == "https" and server.hostname and not server.username
            and not server.password and not server.path and not server.query and not server.fragment, 52)
    ca = base64.b64decode(view("certificate-authority-data"), validate=True)
    require(ca.startswith(b"-----BEGIN CERTIFICATE-----"), 52)
    obj = json.loads(kubectl("get", "--raw", "/api/v1/namespaces/" + ns, code=54))
    require(obj["status"]["phase"] == "Active" and obj["metadata"]["name"] == ns, 54)
    return endpoint, ca, obj["metadata"]["uid"]


def resources(state):
    ns, name = state["namespace"], state["reader"]
    meta = {"name": name, "namespace": ns, "labels": {"app.kubernetes.io/managed-by": "logscope"}}
    core = "/api/v1/namespaces/" + ns
    rbac = "/apis/" + RBAC + "/v1/namespaces/" + ns
    sa = dict(apiVersion="v1", kind="ServiceAccount", metadata=meta, automountServiceAccountToken=False)
    role = dict(apiVersion=RBAC + "/v1", kind="Role", metadata=meta, rules=[
        dict(apiGroups=[""], resources=["pods"], verbs=["get", "list"]),
        dict(apiGroups=[""], resources=["pods/log"], verbs=["get"]),
        dict(apiGroups=[""], resources=["events"], verbs=["list"]),
        dict(apiGroups=["apps"], resources=["deployments", "replicasets", "daemonsets", "statefulsets"],
             verbs=["list"]),
        dict(apiGroups=["metrics.k8s.io"], resources=["pods"], verbs=["list"]),
    ])
    binding = dict(apiVersion=RBAC + "/v1", kind="RoleBinding", metadata=meta,
                   roleRef=dict(apiGroup=RBAC, kind="Role", name=name),
                   subjects=[dict(kind="ServiceAccount", name=name, namespace=ns)])
    return [(core + "/serviceaccounts", sa), (rbac + "/roles", role),
            (rbac + "/rolebindings", binding)]


def provision(state):
    for path, obj in resources(state):
        # POST only. Never adopt an existing object, even if its name matches.
        result = json.loads(kubectl("create", "--raw", path, "-f", "-", body=obj))
        state["uids"][obj["kind"]] = result["metadata"]["uid"]
        write(STATE, json.dumps(state))


def revoke(state):
    # UID preconditions protect a new object created with the same name.
    for path, obj in reversed(resources(state)):
        uid = state["uids"].get(obj["kind"])
        if not uid:
            continue
        name, ns = state["reader"], state["namespace"]
        found = kubectl("-n", ns, "get", obj["kind"].lower(), name,
                        "--ignore-not-found", "-o", "json")
        if not found:
            continue
        require(json.loads(found)["metadata"]["uid"] == uid)
        kubectl("delete", "--raw", path + "/" + name, "-f", "-",
                body=dict(apiVersion="v1", kind="DeleteOptions", preconditions=dict(uid=uid)))


def load_state():
    for file in [BASE, STATE, CA, CONFIG]:
        trusted(file)
    state = json.loads(STATE.read_bytes())
    validate(state["cluster"], state["namespace"])
    require(re.fullmatch(r"logscope-reader-[a-f0-9]{16}", state["reader"]))
    server, ca, uid = context(state["namespace"])
    require(uid == state["namespaceUID"] and server == state["server"] and ca == CA.read_bytes())
    return state


def probe(state, token):
    # Check required read permissions without reading any application log.
    server = urlsplit(state["server"])
    ctx = ssl.create_default_context(cafile=str(CA))
    ns = state["namespace"]
    for group, resource, subresource, verb in [
        ("", "pods", "", "list"), ("", "pods", "log", "get"), ("", "events", "", "list"),
        ("apps", "deployments", "", "list"), ("apps", "replicasets", "", "list"),
        ("apps", "statefulsets", "", "list"), ("apps", "daemonsets", "", "list"),
        ("", "secrets", "", "get"), ("", "pods", "exec", "create"),
    ]:
        attributes = dict(group=group, resource=resource, subresource=subresource, verb=verb, namespace=ns)
        body = dict(apiVersion="authorization.k8s.io/v1", kind="SelfSubjectAccessReview",
                    spec=dict(resourceAttributes=attributes))
        conn = http.client.HTTPSConnection(server.hostname, server.port, context=ctx, timeout=4)
        try:
            conn.request("POST", "/apis/authorization.k8s.io/v1/selfsubjectaccessreviews",
                         json.dumps(body), {"Authorization": "Bearer " + token, "Content-Type": "application/json"})
            res = conn.getresponse()
            require(res.status == 201, 56)
            allowed = json.loads(res.read(65536))["status"]["allowed"]
            should_allow = resource != "secrets" and subresource != "exec"
            require(allowed is should_allow, 56)
        finally:
            conn.close()


def renew():
    state = load_state()
    for path, expected in resources(state):
        obj = json.loads(kubectl("get", "--raw", path + "/" + state["reader"]))
        require(obj["metadata"]["uid"] == state["uids"][expected["kind"]])
        for key in ("rules", "roleRef", "subjects"):
            if key in expected:
                require(obj.get(key) == expected[key])
    token = kubectl("-n", state["namespace"], "create", "token", state["reader"],
                    "--duration=1h").decode().strip()
    require(token and len(token) <= 32768 and not any(c.isspace() for c in token), 56)
    probe(state, token)
    trusted(RUN)
    write(TOKEN, token, readable=True)


def agent_config():
    pid = int(system("show", AGENT, "-p", "MainPID", "--value"))
    require(pid > 1, 47)
    for line in Path(f"/proc/{pid}/environ").read_bytes().split(b"\0"):
        if line.startswith(b"LOGSCOPE_KUBE_CONFIG="):
            return line.split(b"=", 1)[1].decode()
    return ""


def restart(config):
    system("daemon-reload")
    system("restart", AGENT)
    time.sleep(1)
    system("is-active", "--quiet", AGENT)
    require(agent_config() == config, 56)


def cleanup(state):
    if TIMER.exists():
        system("disable", "--now", TIMER.name)
    if REFRESH.exists():
        system("stop", REFRESH.name)
    if RUN.exists():
        trusted(RUN)
        TOKEN.unlink(missing_ok=True)
        RUN.rmdir()
    revoke(state)
    for file in [TIMER, REFRESH, PROGRAM, CONFIG, CA, STATE]:
        file.unlink(missing_ok=True)
    BASE.rmdir()
    system("daemon-reload")


def enable(cluster, ns):
    require(not agent_config())
    for file in [BASE, RUN, DROP, REFRESH, TIMER]:
        require(not os.path.lexists(file))
    # A local override outside /etc/systemd must never be shadowed.
    for unit in (REFRESH, TIMER):
        require(system("show", unit.name, "-p", "LoadState", "--value").strip() == b"not-found")
    server, ca, uid = context(ns)
    state = dict(cluster=cluster, namespace=ns, server=server, namespaceUID=uid,
                 reader="logscope-reader-" + secrets.token_hex(8), uids={})
    config = dict(cluster=cluster, namespaces=[ns], server=server, caFile=str(CA),
                  tokenFile=str(TOKEN), nodes=False, clusterOnly=False)
    BASE.mkdir(mode=0o700)
    try:
        os.chown(BASE, 0, grp.getgrnam("logscope-agent").gr_gid)
        BASE.chmod(0o750)
        write(STATE, json.dumps(state))
        write(CA, ca, readable=True)
        write(CONFIG, json.dumps(config), readable=True)
        write(PROGRAM, Path(__file__).read_bytes())
        provision(state)
        write(REFRESH, SERVICE)
        write(TIMER, SCHEDULE)
        system("daemon-reload")
        system("start", REFRESH.name)
        require(TOKEN.is_file() and TOKEN.stat().st_size, 56)
        system("enable", "--now", TIMER.name)
        system("is-active", "--quiet", TIMER.name)
        DROP.parent.mkdir(exist_ok=True)
        trusted(DROP.parent)
        write(DROP, COMMAND)
        restart(str(CONFIG))
    except Exception:
        try:
            if DROP.exists():
                DROP.unlink()
                restart("")
            cleanup(state)
        except Exception:
            raise Failure(57) from None
        raise


def disable(cluster, ns):
    state = load_state()
    require(state["cluster"] == cluster and state["namespace"] == ns)
    for file, content in [(DROP, COMMAND), (REFRESH, SERVICE), (TIMER, SCHEDULE)]:
        if file.exists():
            trusted(file)
            require(file.read_text() == content)
    if DROP.exists():
        DROP.unlink()
        try:
            restart("")
        except Exception:
            write(DROP, COMMAND)
            restart(str(CONFIG))
            raise
    try:
        cleanup(state)
    except Exception:
        raise Failure(57) from None


def main(args):
    require(os.geteuid() == 0, 45)
    os.umask(0o077)
    if args == ["renew"] and Path(__file__) == PROGRAM:
        renew()
        return
    require(os.environ.get("LOGSCOPE_REMOTE_MAINTENANCE") == "1" and len(args) == 3, 45)
    action, cluster, ns = args
    validate(cluster, ns)
    if action == "kube_on":
        enable(cluster, ns)
    elif action == "kube_off":
        disable(cluster, ns)
    else:
        raise Failure(45)


if __name__ == "__main__":
    try:
        main(sys.argv[1:])
    except Failure as error:
        sys.exit(error.code)
    except Exception:
        sys.exit(56)
