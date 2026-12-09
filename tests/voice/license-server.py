# A stand-in for the license server (docs/adr/0021): grants "voice", or the
# comma-separated FEATURES, to the key DA-TEST for 30 days, signed with the test-only keys next to this file
# (Ed25519 and ML-DSA-65, by OpenSSL as the real server may), and logs every
# request it gets to stdout.
# Usage: license-server.py PORT OPENSSL ED25519_PEM MLDSA65_PEM [FEATURES]
import base64
import datetime
import json
import subprocess
import sys
import tempfile
from http.server import BaseHTTPRequestHandler, HTTPServer

PORT, OPENSSL, ED25519, MLDSA65 = sys.argv[1:5]
FEATURES = sys.argv[5].split(",") if len(sys.argv) > 5 else ["voice"]


def sign(key, data):
    # OpenSSL signs Ed25519 and ML-DSA in one shot, which needs a file it can
    # size, not a pipe.
    with tempfile.NamedTemporaryFile() as f:
        f.write(data)
        f.flush()
        out = subprocess.run(
            [OPENSSL, "pkeyutl", "-sign", "-rawin", "-inkey", key, "-in", f.name],
            capture_output=True, check=True,
        )
    return base64.b64encode(out.stdout).decode()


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
            "features": FEATURES,
            "issued_at": now.isoformat(),
            "valid_until": (now + datetime.timedelta(days=30)).isoformat(),
        }).encode()
        body = json.dumps({
            "grant": base64.b64encode(grant).decode(),
            "signature_ed25519": sign(ED25519, grant),
            "signature_mldsa65": sign(MLDSA65, grant),
        }).encode()
        self.send_response(200)
        self.send_header("Content-Type", "application/json")
        self.end_headers()
        self.wfile.write(body)

    def log_message(self, *args):
        pass


HTTPServer(("127.0.0.1", int(PORT)), Handler).serve_forever()
