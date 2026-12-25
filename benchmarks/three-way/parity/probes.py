"""Generate 16 targeted severity probes from the XRechnung 3.0.2 sample release.

Usage: python3 probes.py REFERENCE_DIRECTORY NEW_OUTPUT_DIRECTORY
The validator configuration is unchanged. Check official outcomes independently.
"""

import sys
import xml.etree.ElementTree as ET
from pathlib import Path


def generate(reference, dest):
    root = reference / "samples" / "instances"
    documents = {}

    def add(name, source, *edits):
        data = source.read_bytes()
        for old, new in edits:
            if old.encode() not in data:
                raise ValueError(f"{source}: expected {old!r}")
            data = data.replace(old.encode(), new.encode(), 1)
        ET.fromstring(data)
        documents["probe-" + name + ".xml"] = data

    for syntax in ("ubl", "uncefact"):
        src = root / "standard" / f"01.01a-INVOICE_{syntax}.xml"
        ubl = syntax == "ubl"
        # BR-DE-27 and BR-DE-28. Leave the party's endpoint ID intact.
        email = "cbc:ElectronicMail" if ubl else "ram:URIID"
        add(
            "contact-" + syntax,
            src,
            ("+49 1234-5678", "12"),
            (f"<{email}>seller@email.de", f"<{email}>invalid"),
        )
        # BR-DE-19, BR-DE-26 and PEPPOL-EN16931-R120.
        add("iban-" + syntax, src, ("DE79000000001234567890", "DE78000000001234567890"))
        add("correction-" + syntax, src, (">380<", ">384<"))
        price = 'cbc:PriceAmount currencyID="EUR"' if ubl else "ram:ChargeAmount"
        add("line-price-" + syntax, src, (f"<{price}>288.79", f"<{price}>277.79"))
        # BR-CL-23 and BR-CL-21 are fatal in EN16931, warning in these scenarios.
        add("unit-" + syntax, src, ('unitCode="XPP"', 'unitCode="ZZZ0"'))
        anchor = "<cac:CommodityClassification>" if ubl else "<ram:SellerAssignedID>"
        ident = (
            '<cac:StandardItemIdentification><cbc:ID schemeID="9998">123</cbc:ID>'
            "</cac:StandardItemIdentification>"
            if ubl
            else '<ram:GlobalID schemeID="9998">123</ram:GlobalID>'
        )
        add("item-scheme-" + syntax, src, (anchor, ident + anchor))
        # BR-CO-16, a blocking amount mismatch in the standard scenarios.
        payable = 'cbc:PayableAmount currencyID="EUR"' if ubl else "ram:DuePayableAmount"
        add("payable-" + syntax, src, (f"<{payable}>336.9", f"<{payable}>340.5"))

    # Elevate UBL-CR-646 by using sub-lines outside the extension scenario.
    add(
        "sub-lines-ubl",
        root / "extension" / "04.01a-INVOICE_ubl.xml",
        ("#conformant#urn:xeinkauf.de:kosit:extension:xrechnung_3.0", ""),
    )
    # CII-SR-452 and CII-SR-453 have scenario-specific error overrides.
    close = "</ram:SpecifiedTradePaymentTerms>"
    add(
        "terms-uncefact",
        root / "standard" / "01.01a-INVOICE_uncefact.xml",
        (
            close,
            close + "<ram:SpecifiedTradePaymentTerms><ram:Description>Additional terms"
            "</ram:Description>" + close,
        ),
    )
    assert len(documents) == len(set(documents.values())) == 16
    dest.mkdir(parents=True, exist_ok=True)
    for name, data in documents.items():
        path = dest / name
        if path.exists():
            if path.read_bytes() != data:
                raise FileExistsError(path)
        else:
            path.write_bytes(data)


if __name__ == "__main__":
    generate(Path(sys.argv[1]), Path(sys.argv[2]))
