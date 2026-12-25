"""Generate held-out cases for lexical QName rendering and whitespace in XSD errors."""

import sys
from pathlib import Path

base = Path(sys.argv[1])
dupe = (base / "rust-variants-duplicate.xml").read_text()
date = (base / "rust-variants-invalid-ws-multiline.xml").read_text()
out = Path(sys.argv[2])
out.mkdir(exist_ok=True)
uri = "urn:oasis:names:specification:ubl:schema:xsd:CommonBasicComponents-2"


def save(name, text):
    (out / (name + ".xml")).write_bytes(text.encode())


for name, qname in {
    "alias": f'<alt:Name xmlns:alt="{uri}">Other</alt:Name>',
    "default": f'<Name xmlns="{uri}">Other</Name>',
    "different-prefix": '<test:Other xmlns:test="urn:example:custom"/>',
    "no-prefix": "<Extra/>",
    "another-cac": "<cac:Name/>",
    "rebound": '<cbc:Another xmlns:cbc="urn:example:other"/>',
}.items():
    save(name, dupe.replace("<cbc:Name>Other</cbc:Name>", qname, 1))
for name, bad in {
    "lf": "2016-04-\n04",
    "crlf": "2016\r\n-04-04",
    "tab": "aaa\tbbb",
    "two-lines": "abc\n\ndef",
    "char-ref": "2016&#xA;-04-04",
    "mixed": "aa\n \t  bb",
}.items():
    save(name, date.replace("aaa\n  bbb", bad, 1))
