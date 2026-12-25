#!/usr/bin/env python3
"""Compare XRechnung decisions, ordered rule findings and severities with KoSIT."""

import argparse
import hashlib
import json
import tempfile
from collections import Counter
from pathlib import Path

if __package__:
    from . import compare
else:
    import compare

REPORT = "{http://www.xoev.de/de/validator/varl/1}"
INPUT = "{http://www.xoev.de/de/validator/framework/1/createreportinput}"
SVRL = "{http://purl.oclc.org/dsdl/svrl}"


def project(report, source):
    decisions = [e.tag.removeprefix(REPORT) for e in report.findall(f"{REPORT}assessment/*")
                 if e.tag in (REPORT + "accept", REPORT + "reject")]
    if len(decisions) != 1:
        raise ValueError(f"Expected one XRechnung assessment, found {decisions}")
    # Keep duplicates and order. The report's message id is a sequence number,
    # while its code carries the actual Schematron rule or XML diagnostic id.
    return {
        "decision": decisions[0],
        "valid": report.attrib["valid"],
        "processing_error": source.find(INPUT + "processingError") is not None,
        "findings": [{"kind": e.tag.removeprefix(SVRL), **e.attrib} for e in source.iter()
                     if e.tag in (SVRL + "failed-assert", SVRL + "successful-report")],
        "fired_rules": [e.attrib for e in source.iter(SVRL + "fired-rule")],
        "xml_severities": [e.text for e in source.iter(INPUT + "severityCode")],
        "messages": [e.attrib for e in report.iter(REPORT + "message")],
    }


def audit(java_dir, go_dir, count):
    names = {p.name for p in java_dir.glob("*-report.xml")}
    expected = names | {n.removesuffix("-report.xml") + "-reportInput.xml" for n in names}
    if len(names) != count or any({p.name for p in folder.iterdir()} != expected
                                  for folder in (java_dir, go_dir)):
        raise ValueError("Expected one report and one reportInput file per invoice in both runs")

    decisions, ids, flags, roles, codes, levels, xml_severities = (Counter() for _ in range(7))
    fired, processing_errors, accepted_invalid = 0, 0, 0
    for name in sorted(names):
        source_name = name.removesuffix("-report.xml") + "-reportInput.xml"
        pairs = [(compare.xml_tree(folder / name), compare.xml_tree(folder / source_name))
                 for folder in (java_dir, go_dir)]
        java, go = (project(*pair) for pair in pairs)
        for key in java:
            if java[key] != go[key]:
                raise ValueError(f"{name}: {key} differ")
        for filename, a, b in zip((name, source_name), *pairs, strict=True):
            compare.equivalent(a, b, filename)

        decisions[java["decision"]] += 1
        if java["decision"] == "accept" and java["valid"] == "false":
            accepted_invalid += 1
        processing_errors += java["processing_error"]
        fired += len(java["fired_rules"])
        xml_severities.update(java["xml_severities"])
        for finding in java["findings"]:
            ids[finding["id"]] += 1
            flags[finding.get("flag", "(absent)")] += 1
            roles[finding.get("role", "(absent)")] += 1
        for message in java["messages"]:
            codes[message["code"]] += 1
            levels[message["level"]] += 1

    return {
        "matched_invoices": count, "matched_xml_files": 2 * count,
        "decisions": decisions, "accepted_with_invalid_report": accepted_invalid,
        "processing_errors": processing_errors,
        "fired_rules": fired, "svrl_findings": ids.total(), "distinct_rule_ids": len(ids),
        "rule_ids": ids, "flags": flags, "roles": roles, "xml_severities": xml_severities,
        "messages": codes.total(), "distinct_codes": len(codes), "codes": codes, "levels": levels,
    }


def run(options):
    files = []
    for path in options.inputs:
        files.extend(sorted(path.rglob("*.xml")) if path.is_dir() else [path])
    if not files or len({p.stem for p in files}) != len(files):
        raise ValueError("Supply invoices with distinct filename stems")
    with tempfile.TemporaryDirectory() as work:
        java, go = Path(work, "Java"), Path(work, "Go")
        java.mkdir()
        go.mkdir()
        reference = compare.execute([options.java, "-jar", options.jar], java, files, options)[2]
        actual = compare.execute([options.go], go, files, options)[2]
        if reference != actual:
            raise ValueError("CLI status, schema, Schematron or acceptance decisions differ")
        result = audit(java, go, len(files))
    with Path(options.jar).open("rb") as jar:
        result["jar_sha256"] = hashlib.file_digest(jar, "sha256").hexdigest()
    return result


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--java", default="java")
    parser.add_argument("--jar", required=True)
    parser.add_argument("--go", default="./validator")
    parser.add_argument("-s", "--scenarios", type=Path, required=True)
    parser.add_argument("-r", "--repository", type=Path)
    parser.add_argument("--output", type=Path, help="write the matching counts to a JSON file")
    parser.add_argument("inputs", nargs="+", type=Path, help="XML invoices or directories")
    parser.set_defaults(rss=False, html=False)
    options = parser.parse_args()
    result = run(options)
    if options.output:
        options.output.write_text(json.dumps(result, indent=2, sort_keys=True) + "\n", encoding="utf-8")
    print(f"{result['matched_invoices']} decisions, {result['svrl_findings']} findings "
          f"({result['distinct_rule_ids']} rule IDs), {result['fired_rules']} fired rules and "
          f"{result['matched_xml_files']} XML files agree.")
    print(f"{result['messages']} final messages agree by ID, code and severity: {dict(result['levels'])}")


if __name__ == "__main__":
    main()
