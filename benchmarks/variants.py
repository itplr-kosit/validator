#!/usr/bin/env python3
"""Generate additional XRechnung 3.0.2 cases for compare.py and parity.py.

Use the official examples as supplied. Editing only the selected tokens keeps
namespace declarations, comments and text intact outside the change under test.
"""

import argparse
import re
import xml.etree.ElementTree as ET
from pathlib import Path


def change(source, old, new, occurrence="all"):
    if old not in source or old == new:
        raise ValueError(f"Expected a change to {old!r} in the original invoice")
    if occurrence == "last":
        return new.join(source.rsplit(old, 1))
    return source.replace(old, new, 1 if occurrence == "first" else -1)


def basic(source, ubl):
    root = "ubl" if ubl else "rsm"
    prefixes = (root, "cac", "cbc") if ubl else (root, "ram", "udt")
    renamed = source
    for prefix, alias in zip(prefixes, ("doc", "group", "value"), strict=True):
        renamed = change(renamed, f"xmlns:{prefix}=", f"xmlns:{alias}=")
        renamed = re.sub(rf"(</?){prefix}:", rf"\g<1>{alias}:", renamed)
    yield "prefixes", renamed
    yield "prefixes-empty", change(renamed, "[Seller name]", "  ")
    default = change(source, f"xmlns:{root}=", "xmlns=")
    yield "default-namespace", re.sub(rf"(</?){root}:", r"\1", default)

    note = "Es gelten unsere Allgem. Geschäftsbedingungen, die Sie unter […] finden."
    for name, text in (
        ("unicode", "  Köln &amp; Zürich &lt;2026&gt;\n東京 – café / café 📄  "),
        ("cdata", "<![CDATA[<Vertrag> A & B]]>"),
        ("whitespace", " \n\t "),
        ("split", "Text<!--split--> mit <?example test?>Markierung"),
    ):
        yield "note-" + name, change(source, note, text)
    yield "line-note", change(source, "Die letzte Lieferung", "Vermerk &amp; Erläuterung")
    yield "empty-contact", change(source, "nicht vorhanden", "")
    yield "contact-format", change(change(source, "seller@email.de", "no-at-sign"), "+49 1234-5678", "xy")
    yield "scheme-value-case", change(source, 'schemeID="EM"', 'schemeID="em"')
    yield "scheme-name-case", change(source, 'schemeID="EM"', 'schemeId="EM"', "first")
    yield "unit-name-case", change(source, 'unitCode="XPP"', 'unitcode="XPP"', "last")
    yield "iban-invalid", change(source, "DE79000000001234567890", "DE79000000001234567891")
    yield "iban-spaces", change(source, "DE79000000001234567890", " DE79 0000 0000 1234 5678 90 ")
    yield "discount", change(source, "Zahlbar sofort ohne Abzug.", "#SKONTO#TAGE=14#PROZENT=2.00#\n")
    yield "discount-invalid", change(source, "Zahlbar sofort ohne Abzug.", "#SKONTO#TAGE=7#PROZENT=2,0#")

    yield "tax-type", change(source, ">VAT<", ">GST<")
    yield "tax-lowercase", change(source, ">VAT<", ">vat<")
    for code in ("Z", "AE", "K", "E", "O", "XX"):
        yield "tax-category-" + code, change(source, ">S<", f">{code}<")
    yield "tax-rate", change(source, ">7<", ">19<", "last")
    yield "currency-mismatch", change(source, 'currencyID="EUR"', 'currencyID="USD"', "last")
    yield "currency-case", change(source, "EUR", "eur")
    yield "payable-rounding", change(source, ">336.9<", ">336.905<", "last")
    yield "tax-rounding", change(source, ">22.04<", ">22.045<")

    # Vary just the unit price around the inclusive XRechnung tolerance.
    price = '<cbc:PriceAmount currencyID="EUR">' if ubl else "<ram:ChargeAmount>"
    for currency, values in (("EUR", ("288.81", "288.811")), ("HUF", ("289.29", "289.291"))):
        for value in values:
            doc = change(source, price + "288.79", price + value)
            yield f"price-{currency}-{value}", doc.replace("EUR", currency)


def lines(source):
    unit = 'unitCode="XPP"'
    for occurrence in ("first", "last", "all"):
        yield f"line-unit-{occurrence}", change(source, unit, 'unitCode="BADUNIT"', occurrence)
        yield f"line-qty-{occurrence}", change(source, unit + ">1<", unit + ">-2<", occurrence)
    both = change(source, unit, 'unitCode="BADUNIT"', "first")
    yield "line-both-ends", change(both, unit + ">1<", unit + ">0<", "last")


def attachments(source):
    filename = ' filename="01_15_Anhang_01.pdf"'
    yield "attachment-no-filename", change(source, filename, "")
    yield "attachment-unicode", change(source, filename, ' filename="Änderung &amp; Beleg.pdf"')
    yield "attachment-unknown-type", change(source, 'mimeCode="application/pdf"', 'mimeCode="application/x-example"')
    yield "attachment-wrapped", change(source, ">JVBERi0x", ">JVBE\nRi0x")
    yield "attachment-invalid", change(source, ">JVBERi0x", ">!VBERi0x")


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("instances", type=Path, help="official XRechnung test suite instances directory")
    parser.add_argument("output", type=Path, help="new directory for generated invoices")
    options = parser.parse_args()
    options.output.mkdir(parents=True)
    for syntax in ("ubl", "uncefact"):
        for seed, generate in (("01.01a", basic), ("01.13a", lines), ("01.15a", attachments)):
            name = f"{seed}-INVOICE_{syntax}.xml"
            source = (options.instances / "standard" / name).read_text(encoding="utf-8")
            cases = generate(source, syntax == "ubl") if generate is basic else generate(source)
            for case, xml in cases:
                # All variants, including schema failures, should remain well-formed.
                ET.fromstring(xml)
                (options.output / f"{case}-{name}").write_bytes(xml.encode("utf-8"))


if __name__ == "__main__":
    main()
