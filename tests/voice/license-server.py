# A stand-in for the license server (docs/adr/0021): grants "voice" to the
# key DA-TEST for 30 days, signed with a test-only key, and logs every request
# it gets to stdout. Usage: license-server.py PORT
import base64
import datetime
import json
import sys
from http.server import BaseHTTPRequestHandler, HTTPServer

from cryptography.hazmat.primitives.asymmetric.ed25519 import Ed25519PrivateKey

# Test-only: tests/voice.nix sets the matching public key.
KEY = Ed25519PrivateKey.from_private_bytes(b"\x42" * 32)


class Handler(BaseHTTPRequestHandler):
    def do_POST(self):
        req = json.loads(self.rfile.read(int(self.headers["Content-Length"])))
        print(json.dumps(req), flush=True)
        if req.get("key") != "DA-TEST":
            self.send_response(404)
            self.end_headers()
            self.wfile.write(b"unknown license key")
            return
        now = datetime.datetime.now(datetime.timezone.utc)
        grant = json.dumps({
            "key": req["key"],
            "device": req["device"],
            "features": ["voice"],
            "issued_at": now.isoformat(),
            "valid_until": (now + datetime.timedelta(days=30)).isoformat(),
        }).encode()
        body = json.dumps({
            "grant": base64.b64encode(grant).decode(),
            "signature": base64.b64encode(KEY.sign(grant)).decode(),
        }).encode()
        self.send_response(200)
        self.send_header("Content-Type", "application/json")
        self.end_headers()
        self.wfile.write(body)

    def log_message(self, *args):
        pass


HTTPServer(("127.0.0.1", int(sys.argv[1])), Handler).serve_forever()
