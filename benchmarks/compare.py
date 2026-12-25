#!/usr/bin/env python3
"""Compare complete CLI runs and their outputs against the Java 1.6.3 JAR."""

import argparse
import datetime
import re
import statistics
import subprocess
import tempfile
import time
import xml.etree.ElementTree as ET
from pathlib import Path

SIMPLE = Path(__file__).resolve().parents[1] / "src/test/resources/examples/simple"
TIMESTAMP = "{http://www.xoev.de/de/validator/framework/1/createreportinput}timestamp"
REPORT_TIME = "{http://www.xoev.de/de/validator/varl/1}timestamp"
DISPLAY_DATE = "{http://www.w3.org/1999/xhtml}dd"


def xml_tree(path):
    # Compare expanded element/attribute names, values, order, exact text,
    # whitespace, comments and processing instructions. Namespace declaration
    # order and lexical prefixes may even vary across Java invocations.
    parser = ET.XMLParser(target=ET.TreeBuilder(insert_comments=True, insert_pis=True))
    root = ET.parse(path, parser=parser).getroot()
    normalize_time(root)
    return root


def display_time(when):
    # The XRechnung stylesheet uses [D].[M].[Y] [H]:[m]:[s]. Only minutes
    # and seconds have two digits by default in format-dateTime().
    return f"{when.day}.{when.month}.{when.year} {when.hour}:{when.minute:02}:{when.second:02}"


def normalize_time(root):
    timestamp = root.find(".//" + TIMESTAMP)
    if timestamp is None:
        timestamp = root.find(".//" + REPORT_TIME)
    if timestamp is not None:
        when = datetime.datetime.fromisoformat(timestamp.text.replace("Z", "+00:00"))
        timestamp.text = "<run time>"
        for node in root.iter(DISPLAY_DATE):
            if node.text == display_time(when):
                node.text = "<display time>"


def equivalent(a, b, path=""):
    path += "/" + str(a.tag).split("}")[-1]
    for attr in ("tag", "attrib", "text", "tail"):
        if getattr(a, attr) != getattr(b, attr):
            raise ValueError(f"{path} {attr} differs")
    if len(a) != len(b):
        raise ValueError(f"{path} has {len(a)} vs {len(b)} children")
    for x, y in zip(a, b):
        equivalent(x, y, path)


def normalized_html(path):
    # Standalone XHTML keeps only the formatted time. Use the actual run
    # timestamp from this document to avoid masking dates in the invoice.
    data = path.read_bytes()
    kind = ET.fromstring(data).get("data-report-type", "null")
    stem = path.name.removesuffix(f"-{kind}.html")
    source = ET.parse(path.with_name(stem + "-reportInput.xml"))
    stamp = source.findtext(".//" + TIMESTAMP)
    when = datetime.datetime.fromisoformat(stamp.replace("Z", "+00:00"))
    display = display_time(when).encode()
    return data.replace(stamp.encode(), b"RUN_TIME").replace(display, b"DISPLAY_TIME")


def verify(java_dir, go_dir):
    expected = {p.name for p in java_dir.iterdir()}
    actual = {p.name for p in go_dir.iterdir()}
    if not expected or actual != expected:
        raise ValueError(f"Different or empty report sets: {expected ^ actual}")
    for name in sorted(expected):
        if name.endswith(".html"):
            if normalized_html(java_dir / name) != normalized_html(go_dir / name):
                raise ValueError(f"{name}: standalone XHTML bytes differ")
            continue
        try:
            equivalent(xml_tree(java_dir / name), xml_tree(go_dir / name))
        except ValueError as exc:
            raise ValueError(f"{name}: {exc}") from exc
    return len(expected), sum(name.endswith(".html") for name in expected)


def execute(cmd, dest, files, options):
    args = [*cmd, "-s", str(options.scenarios), "--serialize-report-input", "-o", str(dest)]
    rss = dest.with_suffix(".rss")
    if options.rss:
        args = ["/usr/bin/time", "-f", "%M", "-o", str(rss), *args]
    if options.html:
        args.append("--extract-html")
    if options.repository:
        args += ["-r", str(options.repository)]
    start = time.perf_counter()
    run = subprocess.run([*args, *files], stdin=subprocess.DEVNULL, capture_output=True)
    elapsed = time.perf_counter() - start
    rows = re.findall(rb"\|\s*([YN])\s*\|\s*([YN])\s*\|\s*(ACCEPTABLE|REJECT|UNDEFINED)\s*\|", run.stdout)
    summary = re.search(rb"Acceptable:\s+(\d+)\s+Rejected:\s+(\d+)(?:\s+Processing errors:\s+(\d+))?", run.stdout)
    if summary is None or len(rows) != len(files):
        raise RuntimeError(f"No complete results from {cmd}: {run.stderr[-1000:]!r}")
    peak = int(rss.read_text().splitlines()[-1]) / 1024 if options.rss else None
    return elapsed, peak, (run.returncode, rows, summary.groups())


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--java", default="java")
    parser.add_argument("--jar", required=True)
    parser.add_argument("--go", required=True, help="path to the compiled Go validator")
    parser.add_argument("-s", "--scenarios", type=Path, default=SIMPLE / "scenarios-with-relative-paths.xml")
    parser.add_argument("-r", "--repository", type=Path)
    parser.add_argument("--html", action="store_true", help="also export and compare standalone XHTML")
    parser.add_argument("--rss", action="store_true", help="use GNU time on Linux to measure peak resident memory")
    parser.add_argument("-n", type=int, default=3, help="paired runs, alternating execution order")
    parser.add_argument("inputs", nargs="*", type=Path, help="files or directories searched recursively for XML")
    options = parser.parse_args()
    files = sorted(SIMPLE.joinpath("input").iterdir()) if not options.inputs else []
    for path in options.inputs:
        files.extend(sorted(path.rglob("*.xml")) if path.is_dir() else [path])
    if not files or options.n < 1:
        parser.error("Supply documents and a positive number of runs")
    if len({p.stem for p in files}) != len(files):
        parser.error("Use distinct document stems to avoid overwriting reports")
    commands = {"Java": [options.java, "-jar", options.jar], "Go": [options.go]}
    samples = {name: [] for name in commands}
    memory = {name: [] for name in commands}
    for i in range(options.n):
        with tempfile.TemporaryDirectory() as tmp:
            results = {}
            order = list(commands)
            if i % 2:
                order.reverse()
            for name in order:
                dest = Path(tmp, name)
                dest.mkdir()
                elapsed, peak, results[name] = execute(commands[name], dest, files, options)
                samples[name].append(elapsed)
                if options.rss:
                    memory[name].append(peak)
            if results["Java"] != results["Go"]:
                raise RuntimeError(f"Exit status or validation decisions differ: {results}")
            count, html = verify(Path(tmp, "Java"), Path(tmp, "Go"))
            outputs = f"{count - html} XML" + (f" and {html} XHTML" if options.html else "")
            print(f"Run {i+1}: {len(files)} decisions, {outputs} files agree. "
                  f"Java {samples['Java'][-1]:.3f}s, Go {samples['Go'][-1]:.3f}s", flush=True)
    java, go = (statistics.median(samples[name]) for name in commands)
    print(f"Median: Java {java:.3f}s, Go {go:.3f}s. Speedup {java/go:.2f}x.")
    if options.rss:
        java, go = (statistics.median(memory[name]) for name in commands)
        print(f"Median peak RSS: Java {java:.1f} MiB, Go {go:.1f} MiB.")


if __name__ == "__main__":
    main()
