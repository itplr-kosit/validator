#!/usr/bin/env python3
"""Compare warm, sequential HTTP validations over persistent loopback connections.

python3 benchmarks/daemon.py --jar validator.jar --go ./validator --check-only
python3 benchmarks/daemon.py --jar validator.jar --go ./validator --also-nodelay
python3 benchmarks/daemon.py --jar validator.jar --go ./validator \
    -s xrechnung/scenarios.xml --input invoice.xml --warmup 200 -n 500
"""

import argparse
import hashlib
import http.client
import math
import socket
import statistics
import subprocess
import tempfile
import time
import urllib.parse
import xml.etree.ElementTree as ET
from contextlib import contextmanager
from pathlib import Path

if __package__:
    from .compare import normalize_time
else:
    from compare import normalize_time


SIMPLE = Path(__file__).resolve().parents[1] / "src/test/resources/examples/simple"
HOST = "127.0.0.1"


@contextmanager
def daemon(command, options, disable_gui=False):
    with running_daemon(command, options, disable_gui) as (client, *_):
        yield client


@contextmanager
def running_daemon(command, options, disable_gui=False, workers=1, poll_interval=0.05):
    """Yield the connected client, PID and monotonic launch/readiness times."""
    with socket.socket() as sock:
        sock.bind((HOST, 0))
        port = sock.getsockname()[1]
    command = command + ["-D", "-H", HOST, "-P", str(port), "-T", str(workers), "-s", str(options.scenarios)]
    if disable_gui:
        command.append("--disable-gui")
    if options.repository:
        command += ["-r", str(options.repository)]
    with tempfile.TemporaryFile() as log:
        started = time.perf_counter()
        proc = subprocess.Popen(command, stdout=log, stderr=subprocess.STDOUT)
        client = http.client.HTTPConnection(HOST, port, timeout=60)
        try:
            deadline = time.monotonic() + 90
            while proc.poll() is None and time.monotonic() < deadline:
                try:
                    client.request("GET", "/server/health")
                    response = client.getresponse()
                    if response.status == 200 and b">UP<" in response.read():
                        break
                except ConnectionRefusedError:
                    pass
                client.close()
                time.sleep(poll_interval)
            else:
                log.seek(0)
                raise RuntimeError("Daemon failed to start\n" + log.read().decode(errors="replace"))
            yield client, proc.pid, started, time.perf_counter()
        finally:
            client.close()
            proc.terminate()
            try:
                proc.wait(timeout=10)
            except subprocess.TimeoutExpired:
                proc.kill()
                proc.wait()


def normalized_xml(body):
    parser = ET.XMLParser(target=ET.TreeBuilder(insert_comments=True, insert_pis=True))
    root = ET.fromstring(body, parser=parser)
    framework = "http://www.xoev.de/de/validator/framework/1/"
    dynamic = {"{" + framework + "daemon}" + name for name in ("freeMemory", "maxMemory", "totalMemory")}
    normalize_time(root)
    for node in root.iter():
        if node.tag in dynamic:
            node.text = ""
    # Compare expanded names, ignoring prefix choices and attribute order.
    return ET.canonicalize(ET.tostring(root), with_comments=True)


def responses(command, options):
    def request(method, uri, data=None, content_type=None):
        headers = {"Content-Type": content_type} if content_type else {}
        client.request(method, uri, data, headers)
        response = client.getresponse()
        body = response.read()
        mime = response.getheader("Content-Type")
        if mime == "application/xml":
            body = normalized_xml(body)
        label = f"{method} {uri} ({content_type}, {len(data or b'')} bytes, GUI {not disabled})"
        return label, (response.status, mime, body)

    for disabled in (False, True):
        with daemon(command, options, disabled) as client:
            for uri in ("/", "/index.html", "/server/health", "/server/config"):
                yield request("GET", uri)
            yield request("PUT", "/")
            yield request("POST", "/", b"<unknown/>", "application/xml")
            if disabled:
                continue
            for file in sorted((SIMPLE / "input").iterdir()):
                path = "/test/a%20" + urllib.parse.quote(file.name) + "?foo=bar"
                yield request("POST", path, file.read_bytes(), "application/xml")
            for uri in ("/img/logo.svg", "/img/docusaurus.png", "/?query", "/%69ndex.html",
                        "/health", "/health/", "/health/index.html", "/unknown", "/my%20file.xml"):
                yield request("GET", uri)
            for mime in (None, "multipart/form-data", "application/xml"):
                for body in (b"", b"<unknown/>"):
                    yield request("POST", "/", body, mime)
            for uri in ("/a/b/", "/a/b", "/", "/hello.xml?arg=abc"):
                yield request("POST", uri, b"<unknown/>", "application/xml")


def check(java, go, options):
    reference = list(responses(java, options))
    actual = list(responses(go, options))
    mismatches = 0
    for (label, expected), (name, result) in zip(reference, actual, strict=True):
        if label != name or expected != result:
            mismatches += 1
            print(f"{label} differs: Java {expected[:2]}, Go {result[:2]}, "
                  f"matching body: {expected[2] == result[2]}")
    print(f"{len(reference) - mismatches}/{len(reference)} matching HTTP statuses, media types and bodies")
    if mismatches:
        raise SystemExit(1)


def measure(command, options, data):
    path = "/" + urllib.parse.quote(options.input.name)
    with daemon(command, options) as client:
        def post():
            client.request("POST", path, data, {"Content-Type": "application/xml"})
            response = client.getresponse()
            body = response.read()
            if response.status not in (200, 406, 422) or response.getheader("Content-Type") != "application/xml":
                raise RuntimeError(f"HTTP {response.status}: {body[:200]!r}")
            return response.status, body

        # Check each response status and parse the first and last reports outside
        # the timed region. The timer includes transferring the entire XML report.
        status, first = post()
        report = normalized_xml(first)
        for _ in range(options.warmup):
            if post()[0] != status:
                raise RuntimeError("Inconsistent warmup status")
        samples = []
        start = time.perf_counter_ns()
        for _ in range(options.n):
            before = time.perf_counter_ns()
            code, last = post()
            samples.append((time.perf_counter_ns() - before) / 1e6)
            if code != status:
                raise RuntimeError("Inconsistent validation status")
        elapsed = (time.perf_counter_ns() - start) / 1e9
        if normalized_xml(last) != report:
            raise RuntimeError("First and last reports differ")
        return (status, hashlib.sha256(report.encode()).hexdigest()), samples, options.n / elapsed


def main():
    parser = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    parser.add_argument("--java", default="java")
    parser.add_argument("--jar", required=True)
    tcp = parser.add_mutually_exclusive_group()
    tcp.add_argument("--also-nodelay", action="store_true", help="measure Java with and without TCP_NODELAY")
    tcp.add_argument("--nodelay", action="store_true", help="enable TCP_NODELAY on the JDK server")
    parser.add_argument("--check-only", action="store_true",
                        help="compare HTTP responses using the bundled simple scenarios instead of timing")
    parser.add_argument("--go", required=True, help="path to the compiled Go validator")
    parser.add_argument("--also-tuned-go", action="store_true",
                        help="also run with GOMAXPROCS=2 and GOGC=300 for the single-worker case")
    parser.add_argument("-s", "--scenarios", type=Path, default=SIMPLE / "scenarios.xml")
    parser.add_argument("-r", "--repository", type=Path)
    parser.add_argument("--input", type=Path, default=SIMPLE / "input/simple.xml")
    parser.add_argument("--warmup", type=int, default=300)
    parser.add_argument("-n", type=int, default=1000, help="timed requests per implementation")
    options = parser.parse_args()
    if options.n <= 0 or options.warmup < 0:
        parser.error("require n > 0 and warmup >= 0")
    if options.scenarios == SIMPLE / "scenarios.xml" and options.repository is None:
        options.repository = SIMPLE / "repository"
    java = [options.java, "-jar", options.jar]
    nodelay = [options.java, "-Dsun.net.httpserver.nodelay=true", "-jar", options.jar]
    if options.check_only:
        if options.scenarios != SIMPLE / "scenarios.xml" or options.repository != SIMPLE / "repository":
            parser.error("--check-only uses the default scenarios and repository")
        check(nodelay if options.nodelay else java, [options.go], options)
        return
    data = options.input.read_bytes()
    print(f"{options.input} ({len(data)} bytes), 1 worker, 1 probe, {options.warmup} warmup, {options.n} timed")
    reference = None
    runs = []
    # Go sets TCP_NODELAY by default. Delayed ACKs on chunked replies can
    # dominate wall time on some systems with the JDK server's defaults.
    if not options.nodelay:
        runs.append(("Java", java))
    if options.also_nodelay or options.nodelay:
        runs.append(("Java TCP_NODELAY", nodelay))
    runs.append(("Go", [options.go]))
    if options.also_tuned_go:
        runs.append(("Go GOMAXPROCS=2 GOGC=300", ["env", "GOMAXPROCS=2", "GOGC=300", options.go]))
    for label, command in runs:
        outcome, samples, rate = measure(command, options, data)
        if reference is not None and reference != outcome:
            raise RuntimeError(f"Different status or normalized report: Java {reference}, {label} {outcome}")
        if reference is None:
            reference = outcome
        p95 = sorted(samples)[math.ceil(options.n * 0.95) - 1]
        print(f"{label} HTTP {outcome[0]}, {rate:.2f} req/s, "
              f"median {statistics.median(samples):.3f} ms, p95 {p95:.3f} ms", flush=True)


if __name__ == "__main__":
    main()
