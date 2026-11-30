"""A fake Home Assistant on the voice agent's Wyoming socket (tests/voice.nix).

client.py <socket or https://host:port> <seconds>

Given a URL it opens the daemon's tunnel (GET /api/ha/voice with the upgrade
headers and the device API token from $TOKEN_FILE) instead of dialling the
socket; anything but 101 prints the status line and exits 1.

Starts the satellite (run-satellite, describe), answers nothing, and prints
one line per event the agent sends for <seconds>: its type, plus the wake
word for a detection and the start stage for run-pipeline. Exits 0 at the
end; a closed connection is an error. Standard library only.
"""

import json
import os
import socket
import ssl
import sys
import time


def send(sock, type_, data=None):
    header = {"type": type_, "version": "1.9.0"}
    body = b""
    if data:
        body = json.dumps(data).encode()
        header["data_length"] = len(body)
    sock.sendall(json.dumps(header).encode() + b"\n" + body)


def read_exact(f, n):
    buf = f.read(n)
    if buf is None or len(buf) < n:
        raise EOFError("connection closed")
    return buf


def connect(target):
    if not target.startswith("https://"):
        sock = socket.socket(socket.AF_UNIX, socket.SOCK_STREAM)
        sock.connect(target)
        return sock, sock.makefile("rb")
    host, port = target.removeprefix("https://").rsplit(":", 1)
    # The device's certificate is self-signed; the integration pins it.
    ctx = ssl._create_unverified_context()
    sock = ctx.wrap_socket(socket.create_connection((host, int(port))))
    token = open(os.environ["TOKEN_FILE"]).read().strip()
    sock.sendall(
        f"GET /api/ha/voice HTTP/1.1\r\nHost: {host}\r\nAuthorization: Bearer {token}\r\n"
        "Connection: Upgrade\r\nUpgrade: wyoming\r\n\r\n".encode()
    )
    f = sock.makefile("rb")
    status = f.readline().decode().strip()
    while f.readline() not in (b"\r\n", b""):
        pass
    if status.split()[1:2] != ["101"]:
        print(status, flush=True)
        sys.exit(1)
    return sock, f


def main():
    target, seconds = sys.argv[1], float(sys.argv[2])
    sock, f = connect(target)
    send(sock, "run-satellite")
    send(sock, "describe")
    end = time.monotonic() + seconds
    while (left := end - time.monotonic()) > 0:
        sock.settimeout(left)
        try:
            line = f.readline()
        except (TimeoutError, socket.timeout):
            break
        if not line:
            raise EOFError("connection closed")
        header = json.loads(line)
        data = header.get("data") or {}
        if header.get("data_length"):
            data.update(json.loads(read_exact(f, header["data_length"])))
        if header.get("payload_length"):
            read_exact(f, header["payload_length"])
        t = header["type"]
        if t == "detection":
            t += " " + data["name"]
        elif t == "run-pipeline":
            t += " " + data["start_stage"]
        elif t == "info":
            t += " " + ",".join(data["satellite"]["active_wake_words"])
        print(t, flush=True)


main()
