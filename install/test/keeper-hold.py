#!/usr/bin/env python3
"""Holds one connection of the SIP keeper, as the server does for a web
caller's call, until it is killed: the install tests use it to see that an
update leaves a keeper with a call alone.

    keeper-hold.py SOCKET UID

Started as root, it enters the socket's folder and then runs as UID, the
server's user and the only one the keeper answers: the folder of a Docker
volume is closed to that user. It prints "held" once the keeper took the
connection and sent Asterisk one SIP request, and reads whatever comes after.
"""
import base64
import os
import pwd
import socket
import sys

path, uid = sys.argv[1], int(sys.argv[2])
os.chdir(os.path.dirname(path))
if os.getuid() != uid:
    try:
        gid = pwd.getpwuid(uid).pw_gid
    except KeyError:
        gid = uid  # the Docker install's user has no entry on the host
    os.setgroups([])
    os.setgid(gid)
    os.setuid(uid)
sock = socket.socket(socket.AF_UNIX, socket.SOCK_STREAM)
sock.connect(os.path.basename(path))
key = base64.b64encode(os.urandom(16)).decode()
sock.sendall(
    (
        "GET /attach?device=keeper-test&owner=install-test HTTP/1.1\r\n"
        "Host: keeper\r\n"
        "Upgrade: websocket\r\n"
        "Connection: Upgrade\r\n"
        f"Sec-WebSocket-Key: {key}\r\n"
        "Sec-WebSocket-Version: 13\r\n"
        "Sec-WebSocket-Protocol: sip\r\n"
        "\r\n"
    ).encode()
)
head = b""
while b"\r\n\r\n" not in head:
    chunk = sock.recv(4096)
    if not chunk:
        sys.exit("the keeper closed the connection: %r" % head)
    head += chunk
if not head.startswith(b"HTTP/1.1 101"):
    sys.exit("the keeper answered: %r" % head.split(b"\r\n", 1)[0])
# One SIP request, as a web caller's REGISTER is: Asterisk shuts a
# WebSocket transport down when no request came within 32 seconds
call = base64.b16encode(os.urandom(8)).decode().lower()
options = (
    "OPTIONS sip:keeper@127.0.0.1 SIP/2.0\r\n"
    f"Via: SIP/2.0/WS keeper-test.invalid;branch=z9hG4bK{call}\r\n"
    "Max-Forwards: 70\r\n"
    f"From: <sip:keeper-test@keeper-test.invalid>;tag={call}\r\n"
    "To: <sip:keeper@127.0.0.1>\r\n"
    f"Call-ID: {call}\r\n"
    "CSeq: 1 OPTIONS\r\n"
    "Content-Length: 0\r\n\r\n"
).encode()
mask = os.urandom(4)
header = bytes([0x81, 0x80 | 126]) + len(options).to_bytes(2, "big") + mask
sock.sendall(header + bytes(b ^ mask[i % 4] for i, b in enumerate(options)))
print("held", flush=True)
while sock.recv(65536):
    pass
sys.exit("the keeper closed the connection")
