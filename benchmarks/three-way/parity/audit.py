"""Audit the fields of XRechnung CLI reports retained under Java, Go, and Rust."""

import base64
import csv
import hashlib
import json
import os
import sys
import xml.etree.ElementTree as ET
from collections import Counter
from itertools import zip_longest
from pathlib import Path

os.chdir(sys.argv[1])
engines = ["Java", "Go"]
if Path("Rust").exists():
    engines.append("Rust")


def local(element):
    return element.tag.split("}")[-1]


def extract(engine, path):
    source = ET.parse(Path(engine, path.stem + "-reportInput.xml")).getroot()
    final = ET.parse(Path(engine, path.stem + "-report.xml")).getroot()
    decisions = [
        local(x) for x in final.findall("./{*}assessment/*") if local(x) in ("accept", "reject")
    ]
    assert len(decisions) == 1
    digest = final.findtext(".//{*}hashValue")
    if digest:
        assert base64.b64decode(digest) == hashlib.sha256(path.read_bytes()).digest(), (
            engine,
            path,
        )
    levels = {
        code: x.get("level")
        for x in final.findall(".//{*}customLevel")
        for code in (x.text or "").split()
    }
    decisions = decisions[0]
    svrl = []
    fired = []
    msgs = []
    locations = []
    for i, rs in enumerate(source.findall("./{*}validationResultsSchematron"), 1):
        for x in rs.findall("./{*}results/{*}schematron-output/*"):
            kind = local(x)
            if kind in ("failed-assert", "successful-report"):
                svrl.append((i, kind, x.get("id"), x.get("flag"), x.get("role")))
                locations.append(x.get("location"))
            if kind == "fired-rule":
                fired.append((i, x.get("id"), x.get("context")))
    for step in final.findall(".//{*}validationStepResult"):
        for m in step.findall("./{*}message"):
            code = m.get("code")
            level = m.get("level")
            msgs.append((step.get("id"), code, level, levels.get(code, level)))
    schema = [
        tuple(
            x.findtext("{*}" + field)
            for field in ("message", "severityCode", "rowNumber", "columnNumber")
        )
        for x in source.findall("./{*}validationResultsXmlSchema/{*}xmlSyntaxError")
    ]
    sch = [x for x in msgs if x[0].startswith("val-sch.")]
    assert len(sch) == len(svrl), (engine, path, len(sch), len(svrl))
    return dict(
        decision=decisions,
        valid=final.get("valid"),
        svrl=svrl,
        locations=locations,
        fired=fired,
        schematron=sch,
        xsd=[x for x in msgs if x[0] == "val-xsd"],
        malformed=[x for x in msgs if x[0] == "val-xml"],
        messages=msgs,
        schema_diagnostics=schema,
    )


def counts(allrows):
    rows = list(allrows.values())
    msgs = [x for r in rows for x in r["messages"]]
    findings = [x for r in rows for x in r["svrl"]]
    return dict(
        n=len(rows),
        decisions=Counter(r["decision"] for r in rows),
        total_messages=len(msgs),
        fired=sum(len(r["fired"]) for r in rows),
        findings=len(findings),
        distinct_rule_ids=len(set(x[2] for x in findings)),
        xsd=sum(len(r["xsd"]) for r in rows),
        xml=sum(len(r["malformed"]) for r in rows),
        raw=Counter(x[2] for x in msgs),
        effective=Counter(x[3] for x in msgs),
        overrides=sum(x[2] != x[3] for x in msgs),
    )


records = {
    engine: {p.name: extract(engine, p) for p in sorted(Path("inputs").glob("*.xml"))}
    for engine in engines
}
java = records["Java"]
summary = dict(
    counts={engine: counts(rows) for engine, rows in records.items()}, matches={}, differences={}
)
for engine in engines[1:]:
    matches = Counter()
    diffs = {}
    for name, row in java.items():
        comp = records[engine][name]
        for field in row:
            if row[field] == comp[field]:
                matches[field] += 1
            else:
                diffs.setdefault(name, {})[field] = {"Java": row[field], engine: comp[field]}
    summary["matches"][engine] = matches
    summary["differences"][engine] = {name: list(data.keys()) for name, data in diffs.items()}
    Path(engine + "-differences.json").write_text(
        json.dumps(diffs, indent=2, ensure_ascii=False) + "\n"
    )
Path("summary.json").write_text(json.dumps(summary, indent=2, ensure_ascii=False) + "\n")
with open("cases.csv", "w") as stream:
    writer = csv.writer(stream)
    writer.writerow(
        [
            "file",
            "sha256",
            *[name.lower() for name in engines],
            "schematron",
            "xsd",
            "xml",
            *[name + " differences" for name in engines[1:]],
        ]
    )
    for name, row in java.items():
        writer.writerow(
            [
                name,
                hashlib.sha256(Path("inputs", name).read_bytes()).hexdigest(),
                *[rows[name]["decision"] for rows in records.values()],
                len(row["svrl"]),
                len(row["xsd"]),
                len(row["malformed"]),
                *[" ".join(d.get(name, [])) for d in summary["differences"].values()],
            ]
        )
print(json.dumps(summary, indent=2)[:5000])

# Keep the raw and configured levels side by side for a per-invoice audit.

for field, fields in [
    ("messages", ["step", "code", "raw_level", "effective_level"]),
    ("svrl", ["step", "type", "id", "flag", "role"]),
]:
    with open(field + ".csv", "w") as stream:
        writer = csv.writer(stream)
        writer.writerow(
            ["file", "ordinal"] + [engine + "_" + f for engine in records for f in fields]
        )
        for name in java:
            items = [by_file[name][field] for by_file in records.values()]
            for i, group in enumerate(zip_longest(*items, fillvalue=("",) * len(fields)), 1):
                writer.writerow([name, i] + [value for entry in group for value in entry])


# Count ordered findings including duplicates, using Java as the baseline.
with open("diagnostics.csv", "w", newline="") as stream:
    writer = csv.writer(stream, lineterminator="\n")
    writer.writerow(["step", "code", "raw_level", "effective_level", "count"])
    for message, count in sorted(
        Counter(m for row in java.values() for m in row["messages"]).items()
    ):
        writer.writerow([*message, count])
assert len(java) == 298
if any(summary["differences"].values()):
    sys.exit("CLI discrepancies found. See the differences JSON files.")
