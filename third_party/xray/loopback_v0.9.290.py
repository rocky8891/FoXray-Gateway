#!/usr/bin/env python3
"""FoXray v0.9.290 loopback Hysteria regression. Never run against deployed services."""
import argparse
import contextlib
import hashlib
import json
import os
from pathlib import Path
import secrets
import socket
import socketserver
import statistics
import struct
import subprocess
import tempfile
import threading
import time
from concurrent.futures import ThreadPoolExecutor
from collections import Counter

IP = "127.0.0.1"
QUERY = bytes.fromhex("abcd01000001000000000000076578616d706c6503636f6d0000010001")


def check(condition, msg):
    if not condition:
        raise RuntimeError(msg)


def dns_reply(q):
    return q[:2] + bytes.fromhex("81800001000100000000") + q[12:] + bytes.fromhex("c00c000100010000001e0004c0000201")


class FakeDNS(socketserver.StreamRequestHandler):
    def handle(self):
        self.request.settimeout(20)
        while header := self.rfile.read(2):
            req = self.rfile.read(int.from_bytes(header, "big"))
            answer = dns_reply(req)
            self.wfile.write(struct.pack("!H", len(answer)) + answer)


def stream(client_port):
    sock = socket.create_connection((IP, client_port), timeout=0.9)
    try:
        sock.sendall(b"CONNECT 192.0.2.1:53 HTTP/1.1\r\nHost: 192.0.2.1:53\r\n\r\n")
        buf = b""
        while b"\r\n\r\n" not in buf:
            c = sock.recv(1024)
            check(c and len(buf) < 4096, "no CONNECT")
            buf += c
        check(b" 200 " in buf, "CONNECT rejected")
        return sock
    except BaseException:
        sock.close()
        raise


def query(sock, half_close=False):
    sock.sendall(struct.pack("!H", len(QUERY)) + QUERY)
    if half_close:
        sock.shutdown(socket.SHUT_WR)
    expected = dns_reply(QUERY)
    data = b""
    while len(data) < len(expected) + 2:
        chunk = sock.recv(len(expected)+2-len(data))
        if not chunk:
            break
        data += chunk
    return data == struct.pack("!H", len(expected)) + expected


def failed_attempt(port):
    start = time.monotonic()
    result = "closed"
    try:
        with stream(port) as sock:
            check(not query(sock), "response in blackhole phase")
    except TimeoutError:
        result = "timeout"
    except ConnectionResetError:
        result = "reset"
    return (time.monotonic() - start) * 1000, result


@contextlib.contextmanager
def core(root, binary, label, config, inherit):
    conf = root / (label + ".json")
    conf.write_text(json.dumps(config))
    env = os.environ.copy()
    env.pop("FOXRAY_XRAY_THP", None)
    if inherit:
        env["FOXRAY_XRAY_THP"] = "inherit"
    p = subprocess.Popen([binary, "run", "-c", conf], env=env, cwd=root,
                         stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)
    try:
        time.sleep(0.35)
        check(p.poll() is None, label+" failed to start")
        yield p
    finally:
        if p.poll() is None:
            p.terminate()
            try:
                p.wait(3)
            except subprocess.TimeoutExpired:
                p.kill()
                p.wait()


def metrics(p, port):
    check(p.poll() is None, "core exited")
    base = Path("/proc") / str(p.pid)
    thp = next(int(s.split()[1]) for s in (base/"status").read_text().splitlines() if s.startswith("THP_enabled:"))
    pss = next(int(s.split()[1]) for s in (base/"smaps_rollup").read_text().splitlines() if s.startswith("Pss:"))
    rows = [s.split() for s in (base/"net/tcp").read_text().splitlines()[1:]]
    wait = sum(r[1] == "0100007F:%04X" % port and r[3] == "08" for r in rows)
    return dict(wait=wait, fd=len(list((base/"fd").iterdir())), thp=thp, pss_kib=pss)


def check_gateway(test_binary, root, candidate, service, resolver, sink, proc, port):
    env = dict(os.environ, FOXRAY_TEST_LOOPBACK_PROXY_PORT=str(port))
    with subprocess.Popen([test_binary, "-test.run=^TestProxyDNSLoopback$", "-test.v", "-test.timeout=55s"],
                          cwd=root, env=env, stdout=subprocess.PIPE, stderr=subprocess.STDOUT, text=True) as test:
        try:
            for line in test.stdout:
                print(line, end="", flush=True)
                if line.strip() == "FOXRAY_TEST_RESTORE":
                    break
            else:
                raise RuntimeError("gateway never reached recovery phase")
            check(sink.recv(2048, socket.MSG_DONTWAIT), "no attempted QUIC traffic")
            sink.close()
            last = metrics(proc, port)
            print("gateway after outage", last, flush=True)
            check(last["wait"] == 0, "residual CLOSE_WAIT")
            threading.Thread(target=resolver.serve_forever, daemon=True).start()
            with core(root, candidate, "server", service, False):
                print(test.stdout.read(), flush=True)
                check(test.wait() == 0, "DNS recovery failed")
            resolver.shutdown()
        finally:
            if test.poll() is None:
                test.kill()


def run(args, binary, label, tag, inherit=False):
    with tempfile.TemporaryDirectory() as tmp, socket.socket(socket.AF_INET, socket.SOCK_DGRAM) as sink, \
            socketserver.ThreadingTCPServer((IP, 0), FakeDNS) as resolver:
        root = Path(tmp)
        sink.bind((IP, 0))
        udp = sink.getsockname()[1]
        with socket.socket() as free:
            free.bind((IP, 0))
            port = free.getsockname()[1]
        cert, key = root/"crt.pem", root/"key.pem"
        subprocess.run(["openssl", "req", "-x509", "-newkey", "ec", "-pkeyopt", "ec_paramgen_curve:prime256v1",
                        "-nodes", "-subj", "/CN=localhost", "-addext", "subjectAltName=DNS:localhost",
                        "-days", "1", "-keyout", key, "-out", cert], check=True, stderr=subprocess.DEVNULL)
        pin = hashlib.sha256(subprocess.check_output(["openssl", "x509", "-in", cert, "-outform", "der"])).hexdigest()
        auth = secrets.token_hex(16)
        hy = dict(network="hysteria", security="tls", hysteriaSettings=dict(version=2, auth=auth))
        client = dict(inbounds=[dict(tag=tag, listen=IP, port=port, protocol="http", settings={})],
                      outbounds=[dict(protocol="hysteria", settings=dict(version=2, address=IP, port=udp),
                                      streamSettings=dict(**hy, tlsSettings=dict(serverName="localhost", alpn=["h3"],
                                                                                 pinnedPeerCertSha256=pin)))])
        service = dict(inbounds=[dict(listen=IP, port=udp, protocol="hysteria",
                                       settings=dict(version=2, users=[dict(auth=auth)]),
                                       streamSettings=dict(**hy, tlsSettings=dict(alpn=["h3"], certificates=[
                                           dict(certificateFile=str(cert), keyFile=str(key))])))],
                       outbounds=[dict(protocol="freedom", settings=dict(
                           finalRules=[dict(action='allow', ip=[IP+'/32'], port=resolver.server_address[1], network='tcp')],
                           redirect=IP+":"+str(resolver.server_address[1])))])
        with core(root, binary, "client", client, inherit) as proc:
            initial = metrics(proc, port)
            print(label, "initial", initial, flush=True)
            if label == "burst":
                return check_gateway(args.gateway_burst.resolve(), root, binary, service, resolver, sink, proc, port)
            if label == "inherit":
                return initial
            if args.healthy:
                sink.close()
                threading.Thread(target=resolver.serve_forever, daemon=True).start()
                with core(root, binary, "server", service, False):
                    durations = []
                    for n in range(args.count):
                        started = time.monotonic()
                        with stream(port) as sock:
                            check(query(sock, half_close=n % 2 == 1), f"{label} query {n} failed")
                        durations.append((time.monotonic()-started) * 1000)
                    print(label, "successful", len(durations), "half_closed", len(durations)//2,
                          "p95_ms", round(sorted(durations)[(len(durations)*95-1)//100], 2), flush=True)
                resolver.shutdown()
                return initial
            if label == "gateway":
                # The Go test drives the real resolver and signals when to
                # restore the tunnel, without extra client queries.
                env = dict(os.environ, FOXRAY_TEST_LOOPBACK_PORT=str(port))
                with subprocess.Popen([args.gateway_test.resolve(), "-test.run=^TestDNSGuardLoopback$",
                                       "-test.v", "-test.timeout=180s"], cwd=root, env=env) as test:
                    try:
                        until = time.monotonic() + 140
                        while not (root/"restore-loopback").exists():
                            check(test.poll() is None and time.monotonic() < until, "gateway outage phase")
                            time.sleep(.05)
                        check(sink.recv(2048, socket.MSG_DONTWAIT), "no QUIC traffic")
                        last = metrics(proc, port)
                        print(label, "end of outage", last, flush=True)
                        check(last["wait"] == 0 and last["fd"] <= initial["fd"]+3, "gateway residual resources")
                        sink.close()
                        threading.Thread(target=resolver.serve_forever, daemon=True).start()
                        with core(root, binary, "server", service, False):
                            check(test.wait(45) == 0, "gateway recovery")
                        resolver.shutdown()
                    finally:
                        if test.poll() is None:
                            test.kill()
                return initial
            snap = []
            start = time.monotonic()
            with ThreadPoolExecutor(12) as pool:
                futures = []
                for i in range(args.count):
                    time.sleep(max(0, start + i / 5 - time.monotonic()))
                    futures.append(pool.submit(failed_attempt, port))
                    if i % 25 == 0:
                        snap.append(metrics(proc, port))
                latencies, outcomes = zip(*(f.result() for f in futures))
            time.sleep(1)
            last = metrics(proc, port)
            snap.append(last)
            print(label, args.count, dict(Counter(outcomes)), "median_ms", round(statistics.median(latencies), 1),
                  "max_sample", {k: max(v[k] for v in snap) for k in last}, "last", last, flush=True)
            check(sink.recv(2048, socket.MSG_DONTWAIT), "no attempted QUIC traffic")
            if label == "control":
                check(last['wait'] > 0, 'baseline did not reproduce')
                return initial
            check(last["thp"] == 0 and last["wait"] == 0 and last["fd"] <= initial["fd"]+3, "residual resources")
            check(600 < statistics.median(latencies) < 899, "short dial deadline not observed")
            sink.close()
            threading.Thread(target=resolver.serve_forever, daemon=True).start()
            with core(root, binary, "server", service, False):
                with stream(port) as s:
                    check(query(s), "failed to recover")
                    time.sleep(11)
                    check(query(s), "established stream interrupted")
                print(label, "recovered, stream OK after 11s", flush=True)
            resolver.shutdown()


def main():
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument("--candidate", type=Path, required=True)
    p.add_argument("--control", type=Path)
    mode = p.add_mutually_exclusive_group()
    mode.add_argument("--healthy", action="store_true", help="normal and half-closed connections without an outage")
    mode.add_argument("--gateway-burst", type=Path, help="run FoXray DNS 50 queries per second in isolation")
    mode.add_argument("--gateway-test", type=Path, help="optional Go gateway test binary for integrated 600-query trial")
    p.add_argument("--count", type=int, default=600, choices=range(5, 601), metavar="5..600")
    a = p.parse_args()
    if a.gateway_burst:
        return run(a, a.candidate.resolve(), "burst", "probe-test")
    jobs = [(a.candidate.resolve(), "smart", "smartdns-proxy"), (a.candidate.resolve(), "node", "probe-test")]
    if a.control:
        jobs.append((a.control.resolve(), "control", "smartdns-proxy"))
    if a.gateway_test:
        jobs.append((a.candidate.resolve(), "gateway", "smartdns-proxy"))
    native = run(a, a.candidate.resolve(), "inherit", "smartdns-proxy", True)
    # Keep latency comparisons sequential: the three local servers otherwise
    # compete for the same Python responder and host CPUs.
    with ThreadPoolExecutor(1 if a.healthy else len(jobs)) as pool:
        for f in [pool.submit(run, a, *job) for job in jobs]:
            f.result()
    default = int(next(s.split()[1] for s in Path("/proc/self/status").read_text().splitlines() if s.startswith("THP_enabled:")))
    check(native["thp"] == default, "THP inheritance")


if __name__ == "__main__":
    main()
