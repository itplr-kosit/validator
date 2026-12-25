#!/usr/bin/env python3
"""Generate the negative cases from the XRechnung 3.0.2 UBL and CII examples."""

import argparse
from pathlib import Path


def examples(source, syntax):
    ubl = syntax == "ubl"
    prefix = "cbc" if ubl else "ram"
    buyer = f"<{prefix}:BuyerReference>04011000-12345-03</{prefix}:BuyerReference>"
    replacements = {
        "bad-currency": ("EUR", "BUG"),
        "bad-date": ("2016-04-04", "2016-13-40") if ubl else ("20160404", "20161340"),
        "bad-structure": ("AccountingSupplierParty", "SupplierParty") if ubl else ("SellerTradeParty", "MissingParty"),
        "bad-type": (">380<", ">9999<"),
        "empty-id": (">123456XX<", "><"),
        "no-buyer": (buyer, ""),
        "unknown": ("urn:oasis:names:specification:ubl:schema:xsd:Invoice-2", "urn:unknown")
                   if ubl else ("CrossIndustryInvoice:100", "CrossIndustryInvoice:99"),
    }
    for case, (old, new) in replacements.items():
        if old not in source:
            raise ValueError(f"{syntax}: missing expected {old!r} in original example")
        yield case, source.replace(old, new)
    yield "malformed", source[:-10]


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("instances", type=Path, help="test suite instances directory")
    parser.add_argument("output", type=Path, help="new directory for generated files")
    options = parser.parse_args()
    options.output.mkdir(parents=True)
    for syntax in ("ubl", "uncefact"):
        name = f"01.01a-INVOICE_{syntax}.xml"
        source = (options.instances / "standard" / name).read_text(encoding="utf-8")
        for case, modified in examples(source, syntax):
            (options.output / f"{case}-{name}").write_bytes(modified.encode("utf-8"))


if __name__ == "__main__":
    main()
