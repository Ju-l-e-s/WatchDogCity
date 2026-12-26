import json
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from pathlib import Path
import socket
import tempfile
import threading
import time
import unittest
from unittest.mock import patch

from sol_transport import post, TransportError


class SolTransportTest(unittest.TestCase):
    def test_local_http(self):
        payload = json.dumps("x" * (256 << 10)).encode()
        calls = []

        class Server(BaseHTTPRequestHandler):
            def log_message(self, *args):
                pass

            def do_POST(self):
                calls.append(self.path)
                self.rfile.read(int(self.headers["Content-Length"]))
                if self.path == "/close":
                    self.connection.shutdown(socket.SHUT_RDWR)
                    return
                if self.path == "/headers":
                    time.sleep(0.6)
                    return
                if self.path == "/redirect":
                    self.send_response(307)
                    self.send_header("Location", "/long")
                    self.end_headers()
                    return
                self.send_response(200)
                self.send_header("X-Request-Id", "req_aabb1122")
                self.send_header("Content-Length", str(len(payload)))
                self.end_headers()
                if self.path == "/truncated":
                    self.wfile.write(b"{}")
                elif self.path == "/body":
                    time.sleep(0.6)
                else:
                    self.wfile.write(payload[:1024])
                    self.wfile.flush()
                    time.sleep(0.03)
                    self.wfile.write(payload[1024:])

        try:
            server = ThreadingHTTPServer(("127.0.0.1", 0), Server)
        except PermissionError:
            self.skipTest("loopback listener forbidden")
        with server as srv, tempfile.TemporaryDirectory() as tmp:
            thread = threading.Thread(target=srv.serve_forever, daemon=True)
            thread.start()
            try:
                # Prove that the configured opener ignores environment proxies.
                with patch.dict("os.environ", {"http_proxy": "http://127.0.0.1:1", "no_proxy": ""}):
                    work = Path(tmp)
                    for label, failure in [
                        ("long", None), ("close", "remote_disconnected"), ("truncated", "body_truncated"),
                        ("headers", "socket_timeout"), ("body", "socket_timeout"), ("redirect", "http_status"),
                    ]:
                        with self.subTest(label=label):
                            args = (f"http://127.0.0.1:{srv.server_port}/{label}",
                                    b"{}", "synthetic-secret", 0.25, work, label)
                            if failure:
                                with self.assertRaises(TransportError):
                                    post(*args)
                            else:
                                self.assertEqual(post(*args), payload)
                            raw = (work / f"{label}.transport.json").read_text()
                            meta = json.loads(raw)
                            self.assertEqual(meta.get("failure"), failure)
                            self.assertNotIn("synthetic-secret", raw)
                            if label in {"long", "truncated", "body"}:
                                self.assertEqual(meta["request_id"], "req_aabb1122")
                            if label in {"headers", "body"}:
                                self.assertEqual(meta["stage"], label)
                            with self.assertRaises(FileExistsError):
                                post(*args)
                self.assertEqual(calls, ["/long", "/close", "/truncated", "/headers", "/body", "/redirect"])
            finally:
                srv.shutdown()
                thread.join()
