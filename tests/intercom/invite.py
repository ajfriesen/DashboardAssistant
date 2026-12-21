# Rings the device directly, not through its registrar, as anyone on the LAN
# could: a well-formed INVITE with an audio offer, sent over UDP to TARGET's
# SIP port. Prints the status line of the first final response, or "timeout".
# Usage: invite.py TARGET USER
import socket
import sys
import uuid

TARGET, USER = sys.argv[1:3]

s = socket.socket(socket.AF_INET, socket.SOCK_DGRAM)
s.connect((TARGET, 5060))
ip, port = s.getsockname()
tag, call_id, branch = uuid.uuid4().hex[:8], uuid.uuid4().hex, "z9hG4bK" + uuid.uuid4().hex[:12]
sdp = (
    "v=0\r\n"
    f"o=stranger 1 1 IN IP4 {ip}\r\n"
    "s=-\r\n"
    f"c=IN IP4 {ip}\r\n"
    "t=0 0\r\n"
    "m=audio 40000 RTP/AVP 0\r\n"
    "a=rtpmap:0 PCMU/8000\r\n"
)
invite = (
    f"INVITE sip:{USER}@{TARGET} SIP/2.0\r\n"
    f"Via: SIP/2.0/UDP {ip}:{port};branch={branch};rport\r\n"
    "Max-Forwards: 70\r\n"
    f'From: "Stranger" <sip:stranger@{ip}>;tag={tag}\r\n'
    f"To: <sip:{USER}@{TARGET}>\r\n"
    f"Call-ID: {call_id}\r\n"
    "CSeq: 1 INVITE\r\n"
    f"Contact: <sip:stranger@{ip}:{port}>\r\n"
    "Content-Type: application/sdp\r\n"
    f"Content-Length: {len(sdp)}\r\n"
    "\r\n" + sdp
)
s.send(invite.encode())
s.settimeout(5)
try:
    while True:
        status = s.recv(65535).decode(errors="replace").split("\r\n", 1)[0]
        # 1xx is provisional; wait for the final answer.
        if not status.startswith("SIP/2.0 1"):
            print(status)
            break
except socket.timeout:
    print("timeout")
