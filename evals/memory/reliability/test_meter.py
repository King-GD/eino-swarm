"""No external provider, credentials or task data are needed for these tests."""

from contextlib import closing
import http.client
import http.server
import io
import json
from pathlib import Path
import tempfile
import threading
import unittest
from unittest.mock import patch

import meter
from meter import ex


class DeliveryTests(unittest.TestCase):
    def test_disconnect_does_not_retry_or_publish_more_output(self):
        class Sink:
            count = 0

            def write(self, data):
                self.count += 1
                raise BrokenPipeError()

        sink = Sink()
        w = meter.Delivery(sink)
        self.assertEqual(w.write(b"a"), 1)
        w.flush()
        self.assertEqual(w.write(b"bc"), 2)
        self.assertEqual(sink.count, 1)
        self.assertEqual(w.detail["closed"], "BrokenPipeError")
        self.assertEqual(w.detail["undelivered"], 3)

        class F(io.BytesIO):
            def flush(self):
                raise ConnectionResetError()

        f = meter.Delivery(F())
        f.write(b"ok")
        f.flush()
        f.write(b"late")
        self.assertEqual(f.getvalue(), b"ok")
        self.assertEqual(f.detail["closed"], "ConnectionResetError")
        self.assertEqual(f.detail["undelivered"], 4)
        with self.assertRaises(OSError):
            with patch.object(sink, "write", side_effect=OSError("unrelated")):
                meter.Delivery(sink).write(b"")

    def test_switch_off_keeps_review_and_memory(self):
        raw = "    enabled: true\n    auto_review: true\n    relevant_context: true\n"
        self.assertEqual(meter.toggle(raw, True), raw[:-5] + "false\n")
        self.assertEqual(meter.toggle(raw, False), raw)
        for bad in ("", raw + raw):
            with self.assertRaises(ValueError):
                meter.toggle(bad, True)

    def test_actual_gateway_collects_last_usage_after_delivery_failure(self):
        tail = b'data: {"usage":{"total_tokens":37}}\n\ndata: [DONE]\n\n'
        calls = []

        class Provider(http.server.BaseHTTPRequestHandler):
            def log_message(self, *args):
                pass

            def do_POST(self):
                calls.append(self.rfile.read(int(self.headers["content-length"])))
                self.send_response(200)
                self.send_header("Content-Type", "text/event-stream")
                self.end_headers()
                self.wfile.write(b"data: {}\n\n")
                self.wfile.write(tail)

        def serve(server):
            thread = threading.Thread(target=server.serve_forever, args=(0.02,))
            thread.start()
            self.addCleanup(thread.join)
            self.addCleanup(server.server_close)
            self.addCleanup(server.shutdown)
            return server.server_port

        upstream = serve(http.server.ThreadingHTTPServer(("127.0.0.1", 0), Provider))
        with tempfile.TemporaryDirectory() as work:
            log = Path(work) / "gateway.jsonl"
            cfg = dict(
                observations=str(log),
                agent_token="fixture",
                providers={
                    "eval": dict(catalog=["m"], base_url=f"http://127.0.0.1:{upstream}")
                },
            )
            a = meter.Activity()
            proxy = ex.gateway.make_server(
                cfg,
                "127.0.0.1",
                0,
                inspect_model=lambda body: a.inspect(lambda _: {}, body),
            )
            a.install(proxy)
            dest = serve(proxy)
            msg = json.dumps(
                dict(model="m", messages=[dict(role="system", content="fixture")])
            ).encode()

            def collect():
                with closing(
                    http.client.HTTPConnection("127.0.0.1", dest, timeout=3)
                ) as client:
                    client.request(
                        "POST",
                        "/model/eval/chat/completions",
                        body=msg,
                        headers={"Authorization": "Bearer fixture"},
                    )
                    try:
                        return client.getresponse().read()
                    except http.client.RemoteDisconnected:
                        return b""

            self.assertEqual(collect(), b"data: {}\n\n" + tail)
            base = meter.Delivery.write

            def fail(w, chunk):
                if not w.detail["closed"]:
                    with patch.object(w.writer, "write", side_effect=BrokenPipeError):
                        return base(w, chunk)
                return base(w, chunk)

            with patch.object(meter.Delivery, "write", fail):
                self.assertEqual(collect(), b"")
            a.wait(budget=2, stable=0.02)
            self.assertTrue(a.quiet)
            self.assertEqual(calls, [msg, msg])
            self.assertEqual([r["closed"] for r in a.receipts], ["", "BrokenPipeError"])
            rows = [json.loads(line) for line in log.read_text().splitlines()]
            self.assertEqual(
                [r["skill_index"]["delivery"] for r in rows[::2]],
                [r["id"] for r in a.receipts],
            )
            for r in rows[1::2]:
                self.assertTrue(r["stream_completed"])
                self.assertFalse(r["error_class"])
                self.assertEqual(r["raw_usage"], dict(total_tokens=37))
            self.assertEqual(log.stat().st_mode & 0o777, 0o600)
            self.assertNotIn("fixture", log.read_text())

    def test_busy_cannot_be_reported_as_idle(self):
        state = meter.Activity()
        state.active = 1
        state.wait(budget=0.01, stable=0.01)
        self.assertTrue(state.waited)
        self.assertFalse(state.quiet)
