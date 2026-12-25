"""Reconcile per-mode HTTP results and compare schema coordinates with the original CLI reports."""

import csv
import json
import sys
from pathlib import Path

from check import fields

cli, ref, out = map(Path, sys.argv[1:4])
engines = ["Go"] + (["Rust"] if (cli / "Rust").exists() else [])
results = {name: json.loads((out / (name + ".json")).read_text()) for name in engines}
for engine, r in results.items():
    assert r["fresh"]["mismatches"] == r["reuse"]["mismatches"]
    assert all(r[mode]["requests"] == 298 for mode in ("fresh", "reuse"))
    assert all(set(diff) == {"schema"} for diff in r["fresh"]["mismatches"].values())
stats = {}
coords = []
for p in sorted((cli / "inputs").glob("*.xml")):
    name = p.name
    report = p.stem + "-report.xml"
    base = fields((cli / "Java" / report).read_bytes())
    http = fields((ref / report).read_bytes())
    assert {k: v for k, v in base.items() if k != "schema"} == {
        k: v for k, v in http.items() if k != "schema"
    }, name
    if not base["schema"]:
        continue
    for engine in engines:
        assert fields((cli / engine / report).read_bytes())["schema"] == base["schema"]
    server = {}
    for engine, r in results.items():
        diff = r["fresh"]["mismatches"].get(name, {}).get("schema")
        if diff:
            assert [tuple(x) for x in diff["expected"]] == http["schema"]
        server[engine] = [tuple(x) for x in diff["actual"]] if diff else http["schema"]
        assert len(base["schema"]) == len(http["schema"]) == len(server[engine])
    for n, diagnostics in enumerate(zip(base["schema"], http["schema"], *server.values()), 1):
        assert len({d[2] for d in diagnostics}) == 1, name
        coords.append([name, n, *[entry for d in diagnostics for entry in d[:2]]])
for index, engine in enumerate(engines):
    col = 6 + index * 2
    observations = results[engine]["fresh"]
    different = [r for r in coords if r[4:6] != r[col : col + 2]]
    stats[engine] = dict(
        cases_per_mode=observations["requests"],
        full_matches_per_mode=observations["matched"],
        decision_code_severity_matches_per_mode=observations["requests"],
        total_schema_diagnostics=len(coords),
        matching_diagnostic_text=len(coords),
        matching_positions=len(coords) - len(different),
        positions_matching_cli=sum(r[2:4] == r[col : col + 2] for r in coords),
        cases_with_different_positions=len({r[0] for r in different}),
        different_lines=sum(r[4] != r[col] for r in coords),
        different_columns=sum(r[5] != r[col + 1] for r in coords),
    )
with (out / "positions.csv").open("w", newline="") as f:
    w = csv.writer(f)
    w.writerow(
        [
            "input",
            "ordinal",
            "cli_line",
            "cli_column",
            "java_http_line",
            "java_http_column",
            *[f"{e.lower()}_http_{field}" for e in engines for field in ("line", "column")],
        ]
    )
    w.writerows(coords)
(out / "summary.json").write_text(json.dumps(stats, indent=2) + "\n")
print(json.dumps(stats, indent=2))
