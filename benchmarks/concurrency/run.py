"""Measure a standalone Go daemon on the 86-invoice XRechnung workload."""
from concurrent.futures import ThreadPoolExecutor
from contextlib import closing
from hashlib import sha256
from pathlib import Path
from time import perf_counter as clock, sleep
from urllib.parse import quote
from xml.etree import ElementTree as ET
import base64
import csv
import http.client
import json
import math
import os
import platform
import random
import socket
import subprocess
import sys
import threading

first = '01.01a-INVOICE_ubl.xml'
host = '127.0.0.1'
workers = 16
orders = [[1, 2, 4, 8, 16], [16, 8, 4, 2, 1], [4, 16, 2, 8, 1], [1, 8, 2, 16, 4]]


def signature(data):
    doc = ET.fromstring(data)
    return (
        doc.findtext('./{*}documentIdentification/{*}documentHash/{*}hashValue'),
        doc.get('valid'),
        doc.find('.//{*}assessment/{*}accept') is not None,
        [(m.get('code'), m.get('level')) for m in doc.findall('.//{*}message')],
    )


def mem(pid):
    fields = {
        line.split(':')[0]: int(line.split()[1]) / 1024
        for line in Path(f'/proc/{pid}/status').read_text().splitlines()
        if line.startswith(('VmRSS:', 'VmHWM:'))
    }
    return (fields['VmRSS'], fields['VmHWM'])


def p95(vals):
    return sorted(vals)[math.ceil(0.95 * len(vals)) - 1]


def connect(port):
    return http.client.HTTPConnection(host, port, timeout=60)


def validate(c, name, keep):
    headers = {'Connection': 'keep-alive' if keep else 'close', 'Content-Type': 'application/xml'}
    path = '/' + quote(name)
    start = clock()
    c.request('POST', path, invoices[name], headers)
    response = c.getresponse()
    body = response.read()
    end = clock()
    assert response.status == 200 and (not keep or c.sock is not None), (response.status, name)
    if not keep:
        c.close()
    return (name, start, end, body)


def check(rows):
    for name, start, end, body in rows:
        result = signature(body)
        assert result == expected[name], (name, result, expected[name])


def batch(port, clients, keep, docs):
    # A shared iterator supplies the next invoice to each available client.
    queue = iter(docs)
    ready = threading.Barrier(clients, timeout=15)

    def worker(_):
        with closing(connect(port)) as c:
            if keep:
                c.connect()
            ready.wait()
            return [validate(c, name, keep) for name in queue]
    with ThreadPoolExecutor(max_workers=clients) as pool:
        rows = [row for block in pool.map(worker, range(clients)) for row in block]
    assert len(rows) == len(docs)
    elapsed = max((row[2] for row in rows)) - min((row[1] for row in rows))
    # Parse and verify every response outside the timed interval.
    check(rows)
    return (elapsed, [(n, (b - a) * 1000, len(body)) for n, a, b, body in rows])


def trial(engine, i, loads):
    with socket.socket() as sock:
        sock.bind((host, 0))
        port = sock.getsockname()[1]
    command = [files[engine], '-s', cfg, '-D', '-H', host, '-P', str(port), '-G', '-T', str(workers)]
    with (out / f'{engine}-{i}.log').open('wb') as log:
        begin = clock()
        proc = subprocess.Popen(command, stdout=log, stderr=subprocess.STDOUT, stdin=subprocess.DEVNULL)
        try:
            while clock() - begin < 30:
                assert proc.poll() is None, engine
                try:
                    with closing(connect(port)) as c:
                        c.request('GET', '/server/health', headers={'Connection': 'close'})
                        response = c.getresponse()
                        assert response.status == 200 and b'>UP<' in response.read()
                        ready = clock() - begin
                        break
                except ConnectionRefusedError:
                    sleep(0.005)
            else:
                raise TimeoutError(engine)
            with closing(connect(port)) as c:
                row = validate(c, first, False)
            first_ms = 1000 * (row[2] - begin)
            check([row])
            sleep(2)
            idle = mem(proc.pid)[0]
            print(engine, i, 'ready/first ms', round(1000 * ready), round(first_ms), 'idle MiB', round(idle), flush=True)
            for keep in (False, True):
                batch(port, 8, keep, list(invoices))
            for idx, clients in enumerate(loads):
                docs = []
                rng = random.Random(i * 100 + clients)
                for _ in range(4 if clients >= 8 else 2):
                    sample = list(invoices)
                    rng.shuffle(sample)
                    docs.extend(sample)
                for keep in [True, False] if (i + idx) % 2 else [False, True]:
                    elapsed, times = batch(port, clients, keep, docs)
                    rss, hwm = mem(proc.pid)
                    key = [engine, i, 'reuse' if keep else 'fresh', clients]
                    rate = len(docs) / elapsed
                    tail = p95([t for n, t, b in times])
                    requests.writerows(([*key, n, round(t, 5), b] for n, t, b in times))
                    batches.writerow([*key, len(docs), elapsed, rate, tail, rss, hwm])
                    print(*key, round(rate, 2), 'inv/s', round(tail, 2), 'ms', flush=True)
                    rf.flush()
            sleep(3)
            quiet, peak = mem(proc.pid)
            processes.writerow([engine, i, ready * 1000, first_ms, idle, quiet, peak])
            print(engine, i, 'post/peak MiB', round(quiet), round(peak), flush=True)
        finally:
            proc.terminate()
            try:
                proc.wait(timeout=5)
            except subprocess.TimeoutExpired:
                proc.kill()
                proc.wait()


if __name__ == '__main__':
    if len(sys.argv) != 4 or not __debug__:
        raise SystemExit('Run python3 run.py REF GO_EXECUTABLE OUTPUT_DIR with assertions enabled')
    ref, go = [Path(p).resolve() for p in sys.argv[1:3]]
    out = Path(sys.argv[3]).resolve()
    out.mkdir(parents=True, exist_ok=True)
    cfg = ref / 'config/scenarios.xml'
    suite = sorted((ref / 'samples/instances').rglob('*.xml'))
    files = {'Go': go, 'KoSIT': ref / 'validator.jar', 'scenarios': cfg, **{p.name: p for p in suite}}
    assert len(suite) == 86 and len(files) == 89
    invoices = {p.name: p.read_bytes() for p in suite}
    expected = {p.name: signature((ref / 'java-suite' / (p.stem + '-report.xml')).read_bytes()) for p in suite}
    for n, b in invoices.items():
        assert expected[n][0] == base64.b64encode(sha256(b).digest()).decode() and expected[n][2], n
    metadata = dict(
        platform=platform.platform(), cpus=len(os.sched_getaffinity(0)),
        cpu=next(line.split(':')[-1].strip() for line in Path('/proc/cpuinfo').read_text().splitlines()
                 if line.startswith('model name')),
        workers=workers, orders=orders,
        sha256={k: sha256(p.read_bytes()).hexdigest() for k, p in files.items()},
    )
    (out / 'environment.json').write_text(json.dumps(metadata, indent=2) + '\n')
    with (
        (out / 'processes.csv').open('w', buffering=1) as pf,
        (out / 'batches.csv').open('w', buffering=1) as bf,
        (out / 'requests.csv').open('w') as rf,
    ):
        processes, batches, requests = map(csv.writer, (pf, bf, rf))
        columns = ['engine', 'round', 'connection', 'clients']
        processes.writerow(['engine', 'round', 'ready_ms', 'first_report_ms', 'initial_idle_mib',
                             'post_load_idle_mib', 'peak_mib'])
        batches.writerow(columns + ['count', 'elapsed_s', 'invoices_s', 'p95_ms', 'rss_mib', 'peak_mib'])
        requests.writerow(columns + ['invoice', 'ms', 'bytes'])
        for i, loads in enumerate(orders, 1):
            trial('Go', i, loads)
