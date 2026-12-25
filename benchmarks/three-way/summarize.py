"""Recompute the archived summary, or merge fresh launches in a supplied directory."""

import csv
import json
import math
import sys
from collections import Counter, defaultdict
from pathlib import Path
from statistics import median


def load(path):
    with path.open(newline="") as stream:
        return list(csv.DictReader(stream))


def save(path, rows):
    with path.open("w", newline="") as stream:
        writer = csv.DictWriter(stream, fieldnames=rows[0].keys(), lineterminator="\n")
        writer.writeheader()
        writer.writerows(rows)


def p95(values):
    return sorted(values)[math.ceil(len(values) * 0.95) - 1]


def key(row):
    return row["engine"], row["round"], row["connection"], int(row["clients"])


def merge(directory, env):
    """Check full request logs before exporting one compact timing row per batch."""
    docs = [name for name in env["sha256"] if name.endswith(".xml")]
    assert len(docs) == 86
    launches, batches, samples = [], [], []
    for i, order in enumerate(env["engines"], 1):
        for engine in order:
            folder = directory / f"launch-{len(launches) + 1}"
            (launch,) = load(folder / "processes.csv")
            assert (launch["engine"], int(launch["round"])) == (engine, i)
            launches.append(launch)
            by_batch = defaultdict(list)
            for request in load(folder / "requests.csv"):
                by_batch[key(request)].append(request)
            for batch in load(folder / "batches.csv"):
                assert key(batch)[:2] == (engine, str(i))
                requests = by_batch.pop(key(batch))
                copies = 4 if int(batch["clients"]) >= 8 else 2
                assert Counter(r["invoice"] for r in requests) == Counter(docs * copies)
                sample = {k: batch[k] for k in ("engine", "round", "connection", "clients")}
                sample["ms"] = " ".join(r["ms"] for r in requests)
                samples.append(sample)
                batches.append(batch)
            assert not by_batch
    save(directory / "processes.csv", launches)
    save(directory / "batches.csv", batches)
    save(directory / "timings.csv", samples)


def summarize(directory, env):
    engines = [name for name in ("Go", "Rust", "Java") if name in env["engines"][0]]
    rounds = len(env["orders"])
    processes = load(directory / "processes.csv")
    batches = load(directory / "batches.csv")
    samples = load(directory / "timings.csv")
    timings = {key(row): list(map(float, row["ms"].split())) for row in samples}
    assert len(processes) == rounds * len(engines)
    assert len(batches) == len(samples) == len(timings) == len(processes) * 10
    out = {
        "total_requests": sum(map(len, timings.values())),
        "process": {},
        "performance": {},
        "scaling": {},
    }
    for engine in engines:
        launches = [p for p in processes if p["engine"] == engine]
        assert sorted(int(p["round"]) for p in launches) == list(range(1, rounds + 1))
        proc = {
            field: median(float(p[field]) for p in launches)
            for field in launches[0]
            if field not in ["engine", "round"]
        }
        proc["max_peak_mib"] = max(float(p["peak_mib"]) for p in launches)
        out["process"][engine] = proc
        for mode in ["fresh", "reuse"]:
            summary = out["performance"].setdefault(mode, {}).setdefault(engine, {})
            for clients in [1, 2, 4, 8, 16]:
                rates, ms = [], []
                for i in range(1, rounds + 1):
                    group = (engine, str(i), mode, clients)
                    (block,) = [b for b in batches if key(b) == group]
                    times = timings[group]
                    assert len(times) == int(block["count"]) == (344 if clients >= 8 else 172)
                    rate = len(times) / float(block["elapsed_s"])
                    assert abs(float(block["invoices_s"]) - rate) < 1e-5
                    assert abs(float(block["p95_ms"]) - p95(times)) < 1e-5
                    rates.append(rate)
                    ms.extend(times)
                summary[clients] = dict(
                    n=len(ms), rate=median(rates), low=min(rates), high=max(rates), p95=p95(ms)
                )
            out["scaling"].setdefault(mode, {})[engine] = summary[16]["rate"] / summary[1]["rate"]
    return out


if __name__ == "__main__":
    directory = Path(sys.argv[1]) if len(sys.argv) > 1 else Path(__file__).parent / "results"
    env = json.loads((directory / "environment.json").read_text())
    if (directory / "launch-1").is_dir():
        merge(directory, env)
    summary = json.dumps(summarize(directory, env), indent=2) + "\n"
    if len(sys.argv) > 1:
        (directory / "summary.json").write_text(summary)
    else:
        assert json.loads(summary) == json.loads((directory / "summary.json").read_text())
    print(summary, end="")
