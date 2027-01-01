import http.client
import importlib.util
from pathlib import Path
from tempfile import TemporaryDirectory
import unittest

spec = importlib.util.spec_from_file_location("watch", Path(__file__).with_name("logscope_watch.py"))
watch = importlib.util.module_from_spec(spec)
spec.loader.exec_module(watch)


class WatchTest(unittest.TestCase):
    def test_downtime_and_recovery(self):
        events = []
        with TemporaryDirectory() as temp:
            state = Path(temp) / "status.json"
            for ok in [True, False, True, False, False, False, False, True, True]:
                watch.check(state, lambda: ok, lambda event: not events.append(event))
            self.assertEqual(events, ["down", "recovered"])

    def test_retry_unsent(self):
        def fail():
            raise OSError("offline")

        with TemporaryDirectory() as temp:
            state = Path(temp) / "status.json"
            for _ in range(2):
                watch.check(state, fail, lambda event: False)
            with self.assertRaises(RuntimeError):
                watch.check(state, fail, lambda event: False)
            sent = []
            watch.check(state, fail, lambda event: not sent.append(event))
            self.assertEqual(sent, ["down"])

    def test_malformed_responses_and_channel_text(self):
        events = []
        def notify(event):
            events.append(watch.payload(event))
            return True

        def broken():
            raise http.client.IncompleteRead(b"partial")

        def malformed():
            raise http.client.BadStatusLine("bad")

        with TemporaryDirectory() as temp:
            state = Path(temp) / "status.json"
            for probe in (broken, malformed, broken, broken, lambda: True):
                watch.check(state, probe, notify)
        self.assertEqual([e["event"] for e in events], ["down", "recovered"])
        self.assertNotEqual(events[0]["text"], events[1]["text"])
        for item in events:
            self.assertEqual(item["service"], "logscope")
            self.assertEqual(item["content"], item["text"])
            self.assertIn("Logscope", item["content"])

    def test_encrypted_transport(self):
        with self.assertRaises(ValueError):
            watch.request("http://example.invalid")


if __name__ == "__main__":
    unittest.main()
