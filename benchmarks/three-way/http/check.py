"""Replay the deduplicated XRechnung input set against a 16-worker HTTP daemon."""

import argparse
import base64
import csv
import hashlib
import http.client
import json
import random
import socket
import subprocess
import sys
import threading
import time
import xml.etree.ElementTree as ET
from collections import Counter
from concurrent.futures import ThreadPoolExecutor
from contextlib import closing, contextmanager
from pathlib import Path
from urllib.parse import quote

HOST = "127.0.0.1"
CLIENTS = 16
SCENARIO_HASH = "3e8161a39dfaa6aea4d990b279aab848be4f4c6169e820f354a159bda7693fb0"


def fields(body):
    doc = ET.fromstring(body)
    decisions = [x.tag.rsplit("}", 1)[-1] for x in doc.findall("./{*}assessment/*")]
    (decision,) = [d for d in decisions if d in ("accept", "reject")]
    levels = {
        code: node.get("level")
        for node in doc.findall(".//{*}customLevel")
        for code in (node.text or "").split()
    }
    messages, schema = [], []
    xml_valid = None
    for step in doc.findall(".//{*}validationStepResult"):
        stage = step.get("id")
        if stage == "val-xml":
            xml_valid = step.get("valid")
        for message in step.findall("./{*}message"):
            code, raw = message.get("code"), message.get("level")
            messages.append((stage, code, raw, levels.get(code, raw), message.get("xpathLocation")))
            if stage == "val-xsd":
                schema.append(
                    (message.get("lineNumber"), message.get("columnNumber"), message.text)
                )
    return dict(
        decision=decision,
        valid=doc.get("valid"),
        xml_valid=xml_valid,
        digest=doc.findtext("./{*}documentIdentification/{*}documentHash/{*}hashValue"),
        messages=messages,
        schema=schema,
    )


def reference(folder, http=None):
    statuses = json.loads((http / "status.json").read_text()) if http else None
    with (folder / "cases.csv").open(newline="") as stream:
        hashes = {row["file"]: row["sha256"] for row in csv.DictReader(stream)}
    if len(hashes) != 298 or len(set(hashes.values())) != 298:
        raise ValueError("Expected 298 distinct inputs")
    cases = []
    for name, digest in sorted(hashes.items()):
        source = folder / "inputs" / name
        payload = source.read_bytes()
        expected = fields(((http or folder / "Java") / (source.stem + "-report.xml")).read_bytes())
        if (
            hashlib.sha256(payload).hexdigest() != digest
            or base64.b64decode(expected["digest"]).hex() != digest
        ):
            raise ValueError("Input and Java reference do not agree: " + name)
        expected["status"] = (
            422
            if expected["xml_valid"] == "false"
            else (200 if expected["decision"] == "accept" else 406)
        )
        if statuses is not None:
            expected["status"] = statuses[name]
        cases.append((name, payload, expected))
    if Counter(row["status"] for _, _, row in cases) != {200: 149, 406: 147, 422: 2}:
        raise ValueError("Unexpected decision or XML processing counts in reference")
    return cases


def client(port):
    return http.client.HTTPConnection(HOST, port, timeout=60)


@contextmanager
def serve(binary, scenarios):
    with socket.socket() as sock:
        sock.bind((HOST, 0))
        port = sock.getsockname()[1]
    command = [
        *(binary if isinstance(binary, list) else [binary]),
        "-s",
        scenarios,
        "-D",
        "-G",
        "-H",
        HOST,
        "-P",
        str(port),
        "-T",
        str(CLIENTS),
    ]
    process = subprocess.Popen(
        command, stdout=subprocess.DEVNULL, stderr=sys.stderr, stdin=subprocess.DEVNULL
    )
    try:
        until = time.monotonic() + 60
        while time.monotonic() < until:
            if process.poll() is not None:
                raise RuntimeError(f"Validator exited with status {process.returncode}")
            try:
                with closing(client(port)) as conn:
                    conn.request("GET", "/server/health", headers={"Connection": "close"})
                    reply = conn.getresponse()
                    if reply.status == 200 and b">UP<" in reply.read():
                        break
            except ConnectionRefusedError:
                pass
            time.sleep(0.02)
        else:
            raise TimeoutError("Validator did not become ready")
        yield port
    finally:
        if process.poll() is None:
            process.terminate()
            try:
                process.wait(timeout=5)
            except subprocess.TimeoutExpired:
                process.kill()
                process.wait()


def replay(port, cases, reuse):
    shuffled = list(cases)
    random.Random(1601 if reuse else 1600).shuffle(shuffled)
    ready = threading.Barrier(CLIENTS, timeout=30)
    headers = {"Content-Type": "application/xml", "Connection": "keep-alive" if reuse else "close"}

    def worker(index):
        result = []
        with closing(client(port)) as conn:
            ready.wait()
            for name, payload, expected in shuffled[index::CLIENTS]:
                status, diff = None, {}
                try:
                    sock = conn.sock
                    conn.request("POST", "/" + quote(name), payload, headers)
                    response = conn.getresponse()
                    status, body = response.status, response.read()
                    if reuse and (
                        conn.sock is None or (sock is not None and conn.sock is not sock)
                    ):
                        diff["connection"] = "Persistent connection was not retained"
                    if not reuse:
                        conn.close()
                    got = dict(fields(body), status=status)
                    for key in expected:
                        if expected[key] != got[key]:
                            diff[key] = {"expected": expected[key], "actual": got[key]}
                except Exception as exc:
                    conn.close()
                    diff["request"] = {"error": repr(exc), "status": status}
                result.append((name, status, diff))
        return result

    with ThreadPoolExecutor(max_workers=CLIENTS) as pool:
        results = [r for entries in pool.map(worker, range(CLIENTS)) for r in entries]
    mismatches = {name: diff for name, _, diff in results if diff}
    return dict(
        requests=len(results),
        matched=len(results) - len(mismatches),
        http_status=Counter(str(status) for _, status, _ in results),
        mismatches=mismatches,
    )


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("binary", type=Path)
    parser.add_argument("--parity", type=Path, required=True)
    parser.add_argument("--scenarios", type=Path, required=True)
    parser.add_argument("--http", type=Path, help="Reference HTTP reports and status.json")
    args = parser.parse_args()
    if hashlib.sha256(args.scenarios.read_bytes()).hexdigest() != SCENARIO_HASH:
        raise ValueError("Unexpected XRechnung scenarios.xml")
    cases = reference(args.parity, args.http)
    messages = [m for _, _, expected in cases for m in expected["messages"]]
    report = dict(
        clients=CLIENTS,
        workers=CLIENTS,
        sha256=hashlib.sha256(args.binary.read_bytes()).hexdigest(),
        reference=dict(
            inputs=len(cases),
            messages=len(messages),
            overrides=sum(m[2] != m[3] for m in messages),
            schema=sum(m[0] == "val-xsd" for m in messages),
            schematron=sum(m[0].startswith("val-sch.") for m in messages),
        ),
    )
    with serve(args.binary.resolve(), args.scenarios.resolve()) as port:
        report["fresh"] = replay(port, cases, False)
        report["reuse"] = replay(port, cases, True)
    print(json.dumps(report, indent=2, ensure_ascii=False))
    return int(any(report[mode]["matched"] != len(cases) for mode in ("fresh", "reuse")))


if __name__ == "__main__":
    sys.exit(main())
