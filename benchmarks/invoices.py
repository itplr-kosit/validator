#!/usr/bin/env python3
"""Measure validation of a mixed XRechnung corpus on Linux with both HTTP daemons."""

import argparse
import base64
import csv
import hashlib
import http.client
import json
import math
import os
import random
import statistics
import threading
import time
import urllib.parse
import xml.etree.ElementTree as ET
from concurrent.futures import ThreadPoolExecutor
from contextlib import ExitStack, closing
from pathlib import Path
from queue import Empty, SimpleQueue

if __package__:
    from .daemon import HOST, running_daemon
else:
    from daemon import HOST, running_daemon


def memory(pid):
    """Linux reports the whole process's resident set and high-water mark in KiB."""
    fields = {}
    for line in Path(f"/proc/{pid}/status").read_text().splitlines():
        key, _, value = line.partition(":")
        if key in ("VmRSS", "VmHWM"):
            fields[key] = int(value.split()[0]) / 1024
    return fields["VmRSS"], fields["VmHWM"]


def post(client, item):
    name, path, data = item
    start = time.perf_counter()
    client.request("POST", path, data, {"Content-Type": "application/xml"})
    response = client.getresponse()
    body = response.read()
    end = time.perf_counter()
    if response.status not in (200, 406, 422) or response.getheader("Content-Type") != "application/xml":
        raise RuntimeError(f"{name}: HTTP {response.status}, {body[:160]!r}")
    return name, response.status, body, start, end


def check(responses, expected, hashes):
    # Outside the timed interval, check every report belongs to its request and
    # retains the same decision and effective messages at every concurrency.
    for name, status, body, _, _ in responses:
        root = ET.fromstring(body)
        digest = root.findtext("./{*}documentIdentification/{*}documentHash/{*}hashValue")
        if digest != hashes[name]:
            raise ValueError(f"{name}: missing or incorrect document hash")
        messages = tuple((m.get("code"), m.get("level"), m.get("xpathLocation"), m.text)
                         for m in root.findall(".//{*}message"))
        decision = (status, root.get("valid"), root.find(".//{*}assessment/{*}accept") is not None, messages)
        if expected.setdefault(name, decision) != decision:
            raise ValueError(f"{name}: inconsistent status, decision or messages")


def batch(pool, clients, documents):
    # One synchronous requester per persistent connection, replenished until
    # the queue is empty. Exclude thread startup and connection establishment.
    pending = SimpleQueue()
    for item in documents:
        pending.put(item)
    barrier = threading.Barrier(len(clients), timeout=30)

    def send(client):
        results = []
        barrier.wait()
        while True:
            try:
                item = pending.get_nowait()
            except Empty:
                return results
            results.append(post(client, item))

    jobs = [pool.submit(send, client) for client in clients]
    responses = [r for job in jobs for r in job.result()]
    if sorted(r[0] for r in responses) != sorted(item[0] for item in documents):
        raise RuntimeError("Missing or repeated invoice")
    elapsed = max(r[4] for r in responses) - min(r[3] for r in responses)
    return responses, elapsed


def percentile95(values):
    return sorted(values)[math.ceil(len(values) * .95) - 1]


def run(command, opts, documents, levels, expected, hashes, sample_log):
    workers = max(levels)
    with running_daemon(command, opts, workers=workers, poll_interval=.01) as (client, pid, start, ready):
        before, _ = memory(pid)
        first = post(client, documents[0])
        check([first], expected, hashes)
        measurements = dict(ready_ms=(ready - start) * 1000, first_ms=(first[4] - start) * 1000,
                            ready_mib=before, load={})
        print(f"  Ready {measurements['ready_ms']:.0f} ms, first report {measurements['first_ms']:.0f} ms",
              flush=True)
        with ExitStack() as stack, ThreadPoolExecutor(max_workers=workers) as pool:
            clients = [client]
            for _ in range(workers - 1):
                conn = stack.enter_context(closing(http.client.HTTPConnection(HOST, client.port, timeout=60)))
                conn.connect()
                clients.append(conn)
            warm, _ = batch(pool, clients, documents)
            check(warm, expected, hashes)
            del warm
            for n in levels:
                responses, elapsed = batch(pool, clients[:n], documents)
                samples = [(end - begin) * 1000 for _, _, _, begin, end in responses]
                rate = len(samples) / elapsed
                measurements["load"][n] = dict(per_second=rate, p95_ms=percentile95(samples),
                                               elapsed_s=elapsed, count=len(samples))
                print(f"  {n} clients: {rate:.2f} invoices/s, p95 {percentile95(samples):.2f} ms", flush=True)
                check(responses, expected, hashes)
                for name, status, _, begin, end in responses:
                    sample_log(n, name, status, (end - begin) * 1000)
                del responses
        client.close()
        time.sleep(opts.idle_seconds)
        measurements["idle_mib"], measurements["peak_mib"] = memory(pid)
        print(f"  Idle {measurements['idle_mib']:.1f} MiB, peak {measurements['peak_mib']:.1f} MiB", flush=True)
        return measurements


def summary(trials, samples, levels):
    result = {}
    for label, rows in trials.items():
        stats = {key: statistics.median(r[key] for r in rows)
                 for key in ("ready_ms", "first_ms", "ready_mib", "idle_mib", "peak_mib")}
        stats["load"] = {}
        for n in levels:
            values = samples[label][n]
            rates = [r["load"][n]["per_second"] for r in rows]
            stats["load"][n] = dict(per_second=statistics.median(rates), p50_ms=statistics.median(values),
                                    p95_ms=percentile95(values), count=len(values))
        result[label] = stats
    return result


def compare_speed(results):
    """Report each slower load level without discarding its measurements."""
    for engine, measurements in results.items():
        if engine == "Go":
            continue
        for clients, ref in measurements["load"].items():
            go = results["Go"]["load"][clients]
            if go["per_second"] <= ref["per_second"] or go["p95_ms"] >= ref["p95_ms"]:
                yield (f"{clients} client(s) vs {engine}: Go {go['per_second']:.2f} vs "
                       f"{ref['per_second']:.2f} invoices/s, P95 {go['p95_ms']:.2f} vs "
                       f"{ref['p95_ms']:.2f} ms")


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--java", default="java")
    parser.add_argument("--jar", required=True)
    parser.add_argument("--go", required=True)
    parser.add_argument("-s", "--scenarios", type=Path, required=True)
    parser.add_argument("-r", "--repository", type=Path)
    parser.add_argument("--rounds", default=3, type=int)
    parser.add_argument("--levels", nargs="+", type=int, default=[1, 2, 4, 8])
    parser.add_argument("--idle-seconds", type=float, default=5)
    parser.add_argument("--also-nodelay", action="store_true")
    parser.add_argument("--require-faster", action="store_true",
                        help="fail unless Go wins on throughput and P95 at every measured load and Java setting")
    parser.add_argument("--output", type=Path, required=True, help="directory for summary.json and samples.csv")
    parser.add_argument("instances", type=Path, help="directory of XML documents")
    opts = parser.parse_args()
    levels = opts.levels
    if opts.rounds < 1 or opts.idle_seconds < 0 or min(levels) < 1 or len(set(levels)) != len(levels):
        parser.error("Use positive rounds, distinct positive client counts and a nonnegative idle interval")
    paths = sorted(opts.instances.rglob("*.xml"))
    if len(paths) < max(levels) or len({p.name for p in paths}) != len(paths):
        parser.error("Need distinct document names and at least one invoice per client")
    documents = [(p.name, "/" + urllib.parse.quote(p.name), p.read_bytes()) for p in paths]
    # Start each new daemon with the same small UBL invoice when available.
    documents.sort(key=lambda item: item[0] != "01.01a-INVOICE_ubl.xml")
    hashes = {name: base64.b64encode(hashlib.sha256(data).digest()).decode() for name, _, data in documents}
    commands = {"Java": [opts.java, "-jar", opts.jar], "Go": [opts.go]}
    if opts.also_nodelay:
        commands["Java TCP_NODELAY"] = [opts.java, "-Dsun.net.httpserver.nodelay=true", "-jar", opts.jar]
    trials = {label: [] for label in commands}
    samples = {label: {n: [] for n in levels} for label in commands}
    expected = {}
    opts.output.mkdir(parents=True, exist_ok=True)
    metadata = dict(documents=len(documents), first=documents[0][0], workers=max(levels),
                    idle_seconds=opts.idle_seconds, cpus=len(os.sched_getaffinity(0)),
                    corpus_sha256=hashlib.sha256(json.dumps(hashes, sort_keys=True).encode()).hexdigest(),
                    sha256={k: hashlib.sha256(Path(p).read_bytes()).hexdigest() for k, p in
                            [("jar", opts.jar), ("go", opts.go), ("scenarios", opts.scenarios)]})
    with (opts.output / "samples.csv").open("w", newline="") as log:
        writer = csv.writer(log, lineterminator="\n")
        writer.writerow(["round", "engine", "clients", "document", "http_status", "latency_ms"])
        for i in range(opts.rounds):
            order = list(commands)
            offset = i % len(order)
            order = order[offset:] + order[:offset]
            sequence = levels.copy()
            if i % 2:
                sequence.reverse()
            elif i:
                random.Random(i).shuffle(sequence)
            # Shuffle the corpus identically for each implementation in this round.
            others = documents[1:]
            random.Random(i).shuffle(others)
            for label in order:
                print(f"Round {i + 1} of {opts.rounds}, {label}", flush=True)

                def log_sample(n, name, status, ms):
                    samples[label][n].append(ms)
                    writer.writerow([i + 1, label, n, name, status, f"{ms:.6f}"])

                row = run(commands[label], opts, [documents[0], *others], sequence, expected, hashes, log_sample)
                trials[label].append(row)
                log.flush()
            report = dict(metadata=metadata, trials=trials, summary=summary(trials, samples, levels))
            (opts.output / "summary.json").write_text(json.dumps(report, indent=2) + "\n")
    print(json.dumps(report["summary"], indent=2))
    if opts.require_faster:
        failures = list(compare_speed(report["summary"]))
        if failures:
            raise SystemExit("Speed target missed\n" + "\n".join(failures))


if __name__ == "__main__":
    main()
