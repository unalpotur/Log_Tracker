"""Exercise the SSH helper with private paths, no root, network or real units."""
import importlib.util
import json
from pathlib import Path
import tempfile
import unittest
from unittest.mock import Mock, patch


class KubernetesAccess(unittest.TestCase):
    def setUp(self):
        spec = importlib.util.spec_from_file_location("access", Path(__file__).with_name("kubernetes-access.py"))
        k = self.k = importlib.util.module_from_spec(spec)
        spec.loader.exec_module(k)
        temp = tempfile.TemporaryDirectory()
        self.addCleanup(temp.cleanup)
        root = Path(temp.name)
        for key in ("BASE", "RUN", "DROP", "TIMER", "REFRESH", "STATE", "PROGRAM", "CA", "CONFIG", "TOKEN"):
            setattr(k, key, root / getattr(k, key).relative_to("/"))
        for directory in (k.BASE.parent, k.DROP.parent, k.RUN.parent):
            directory.mkdir(parents=True, exist_ok=True)
        # Disallow any subprocess and privileged changes even if the helper evolves.
        for target in ("subprocess.run", "os.chown", "os.fchown", "grp.getgrnam"):
            mock = patch(target)
            obj = mock.start()
            self.addCleanup(mock.stop)
            if target == "subprocess.run":
                obj.side_effect = AssertionError("external command")
        k.trusted = Mock()
        self.server = ("https://example.invalid", b"test-ca", "ns-uid")
        k.context = Mock(return_value=self.server)
        k.agent_config = Mock(return_value="")
        k.restart = Mock()
        k.system = self.system
        k.kubectl = self.kubectl
        k.probe = Mock()
        self.objects = {}
        self.deleted = []
        self.token = b"temporary-reader-token"

    def system(self, action, unit=None, *args):
        if action == "show":
            return b"not-found"
        if action == "start" and unit == self.k.REFRESH.name:
            self.k.RUN.mkdir()
            self.k.renew()

    def kubectl(self, *args, body=None):
        def encode(obj):
            return json.dumps(obj).encode()

        if args[:2] == ("create", "--raw"):
            kind = body["kind"]
            self.assertEqual(body["metadata"]["namespace"], "vision")
            self.assertIn("/namespaces/vision/", args[2])
            self.assertNotIn(kind.lower(), self.objects)
            obj = json.loads(encode(body))
            obj["metadata"]["uid"] = kind + "-uid"
            self.objects[kind.lower()] = obj
            return encode(obj)
        if args[:2] == ("get", "--raw"):
            return encode(self.objects[args[2].split("/")[-2][:-1]])
        if args[:4] == ("-n", "vision", "create", "token"):
            self.assertEqual(args[4], self.objects["serviceaccount"]["metadata"]["name"])
            self.assertEqual(args[5], "--duration=1h")
            return self.token
        if args[:3] == ("-n", "vision", "get"):
            return encode(self.objects[args[3]]) if args[3] in self.objects else b""
        if args[:2] == ("delete", "--raw"):
            kind = args[2].split("/")[-2][:-1]
            uid = self.objects[kind]["metadata"]["uid"]
            self.assertEqual(body["preconditions"], {"uid": uid})
            self.deleted.append(kind)
            del self.objects[kind]
            return b""
        self.fail("unexpected kubectl request")

    def test_reader_rotation_and_revoke(self):
        k = self.k
        k.enable("kube-3", "vision")
        state = json.loads(k.STATE.read_bytes())
        config = json.loads(k.CONFIG.read_bytes())
        self.assertEqual(config["namespaces"], ["vision"])
        self.assertFalse(config["nodes"] or config["clusterOnly"])
        self.assertFalse(self.objects["serviceaccount"]["automountServiceAccountToken"])
        for rule in self.objects["role"]["rules"]:
            self.assertLessEqual(set(rule["verbs"]), {"get", "list"})
            self.assertLessEqual(set(rule["resources"]), {
                "pods", "pods/log", "events", "deployments", "replicasets", "daemonsets", "statefulsets"})
        self.assertEqual(self.objects["rolebinding"]["subjects"],
                         [dict(kind="ServiceAccount", namespace="vision", name=state["reader"])])
        for path in (k.CONFIG, k.STATE, k.TIMER, k.DROP, k.REFRESH):
            self.assertNotIn(self.token, path.read_bytes())
        self.assertEqual(k.TOKEN.read_bytes(), self.token)
        self.assertEqual(k.TOKEN.stat().st_mode & 0o777, 0o640)
        self.token = b"renewed"
        k.renew()
        self.assertEqual(k.TOKEN.read_bytes(), self.token)
        k.restart.assert_called_once_with(str(k.CONFIG))
        k.disable("kube-3", "vision")
        k.restart.assert_called_with("")
        self.assertEqual(self.deleted, ["rolebinding", "role", "serviceaccount"])
        self.assertFalse(any(p.exists() for p in (k.BASE, k.RUN, k.DROP, k.REFRESH, k.TIMER)))

    def test_existing_config_and_mismatched_namespace_are_protected(self):
        k = self.k
        k.DROP.write_text("manual")
        with self.assertRaises(k.Failure):
            k.enable("kube-3", "vision")
        self.assertEqual(k.DROP.read_text(), "manual")
        self.assertFalse(self.objects)
        k.DROP.unlink()
        k.enable("kube-3", "vision")
        for cluster, ns in (("kube-3", "other"), ("kube-2", "vision")):
            with self.assertRaises(k.Failure):
                k.disable(cluster, ns)
        k.context.return_value = (*self.server[:2], "recreated")
        with self.assertRaises(k.Failure):
            k.disable("kube-3", "vision")
        self.assertTrue(k.DROP.exists())
        self.assertEqual(self.deleted, [])

    def test_replaced_role_is_never_adopted_or_deleted(self):
        k = self.k
        k.enable("kube-3", "vision")
        self.objects["rolebinding"]["metadata"]["uid"] = "another-owner"
        self.token = b"unapproved"
        with self.assertRaises(k.Failure):
            k.renew()
        self.assertNotEqual(k.TOKEN.read_bytes(), self.token)
        with self.assertRaises(k.Failure):
            k.revoke(k.load_state())
        self.assertEqual(self.deleted, [])

    def test_failed_probe_rolls_back_without_agent_restart(self):
        k = self.k
        k.probe.side_effect = k.Failure(56)
        with self.assertRaises(k.Failure) as exc:
            k.enable("kube-3", "vision")
        self.assertEqual(exc.exception.code, 56)
        self.assertFalse(self.objects)
        k.restart.assert_not_called()
        self.assertFalse(any(p.exists() for p in (k.BASE, k.RUN, k.DROP, k.REFRESH, k.TIMER)))

    def test_failed_restart_restores_host_only_config(self):
        k = self.k
        k.restart.side_effect = [k.Failure(56), None]
        with self.assertRaises(k.Failure):
            k.enable("kube-3", "vision")
        k.restart.assert_called_with("")
        self.assertFalse(self.objects)
        self.assertFalse(k.DROP.exists())


if __name__ == "__main__":
    unittest.main()
