"""FoXray v0.9.310. Python 3.9+ client DNS probe. No upload, no dependencies."""
import argparse
import ipaddress
import json
import re
import secrets
import socket
import struct
import time


def read_exact(sock, count, deadline):
    data = bytearray()
    while len(data) < count:
        sock.settimeout(max(0.001, deadline - time.monotonic()))
        part = sock.recv(count - len(data))
        if not part:
            raise EOFError
        data.extend(part)
        if time.monotonic() > deadline:
            raise socket.timeout
    return bytes(data)


def parse(packet, tx, question):
    ident, flags, qd, count, _, _ = struct.unpack_from("!2s5H", packet)
    if ident != tx or flags & 0xf800 != 0x8000 or qd != 1 or packet[12:12+len(question)].lower() != question:
        raise ValueError
    if flags & 512:
        return "truncated", []
    if flags & 15:
        return "rcode_" + str(flags & 15), []
    ips = []
    pos = 12 + len(question)
    for _ in range(count):
        while packet[pos] and packet[pos] <= 63:
            pos += packet[pos] + 1
        if packet[pos] and packet[pos] < 192:
            raise ValueError
        pos += 2 if packet[pos] else 1
        kind, cls, _, size = struct.unpack_from("!HHIH", packet, pos)
        pos += 10
        if pos + size > len(packet):
            raise ValueError
        if (kind, cls, size) == (1, 1, 4) and len(ips) < 16:
            ips.append(socket.inet_ntoa(packet[pos:pos+4]))
        pos += size
    return ("ok" if ips else "no_a"), ips


def probe(server, domain, tcp):
    tx = secrets.token_bytes(2)
    question = b"".join(bytes([len(s)]) + s.encode("ascii") for s in domain.split(".")) + b"\0\0\1\0\1"
    query = struct.pack("!2s5H", tx, 256, 1, 0, 0, 0) + question
    started = time.monotonic()
    row = dict(source="", ips=[])
    try:
        with socket.socket(socket.AF_INET, socket.SOCK_STREAM if tcp else socket.SOCK_DGRAM) as sock:
            sock.settimeout(5)
            sock.connect((server, 53))
            row["source"] = sock.getsockname()[0]
            if tcp:
                sock.sendall(struct.pack("!H", len(query)) + query)
                head = read_exact(sock, 2, started + 5)
                reply = read_exact(sock, int.from_bytes(head, "big"), started + 5)
            else:
                sock.send(query)
                reply = sock.recv(65535)
            row["status"], row["ips"] = parse(reply, tx, question)
    except EOFError:
        row["status"] = "closed"
    except socket.timeout:
        row["status"] = "timeout"
    except ConnectionRefusedError:
        row["status"] = "refused"
    except ConnectionResetError:
        row["status"] = "reset"
    except (ValueError, IndexError, struct.error):
        row["status"] = "invalid"
    except OSError:
        row["status"] = "network_error"
    row["ms"] = round((time.monotonic() - started) * 1000, 2)
    return row


if __name__ == "__main__":
    cli = argparse.ArgumentParser(description=__doc__)
    cli.add_argument("server", type=ipaddress.IPv4Address)
    cli.add_argument("domain")
    args = cli.parse_args()
    name = args.domain.lower().removesuffix(".")
    if int(args.server) >> 24 not in range(1, 224) or len(name) > 253 or not all(
            re.fullmatch(r"[a-z0-9_](?:[a-z0-9_-]{0,61}[a-z0-9_])?", s) for s in name.split(".")):
        cli.error("Expected a unicast DNS IPv4 and ASCII domain")
    address = str(args.server)
    print(json.dumps(dict(format="foxray-dns-1", server=address, domain=name, at=int(time.time()),
                          udp=probe(address, name, False), tcp=probe(address, name, True)), separators=(",", ":")))
