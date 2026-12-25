"""Generate UBL and CII variants for schema recovery and diagnostic checks."""

import re
import sys
from pathlib import Path

ref = Path(sys.argv[1])
inputs = Path(sys.argv[2])
standard = ref / "samples/instances/standard"
u = (standard / "01.01a-INVOICE_ubl.xml").read_text()
c = (standard / "01.01a-INVOICE_uncefact.xml").read_text()
inputs.mkdir(exist_ok=True)


def write(stem, xml):
    (inputs / (stem + ".xml")).write_text(xml)


def drop(x, element, n=1):
    return re.sub("<" + element + "[^>]*>.*?</" + element + ">", "", x, count=n, flags=re.S)


def prior(x, where, added, n=1):
    assert "<" + where + ">" in x
    return x.replace("<" + where + ">", added + "\n    <" + where + ">", n)


write("old-ubl", u.replace("AccountingSupplierParty", "SupplierParty"))
write("old-cii", c.replace("SellerTradeParty", "MissingParty"))
write("bad-date", u.replace("2016-04-04", "2016-02-31"))
write(
    "wrong-supplier-and-customer",
    u.replace("AccountingSupplierParty", "SupplierParty").replace(
        "AccountingCustomerParty", "CustomerParty"
    ),
)
write(
    "unknown-supplier-and-customer",
    u.replace("AccountingSupplierParty", "UnrecognizedSupplier").replace(
        "AccountingCustomerParty", "UnrecognizedCustomer"
    ),
)
write("two-extra-children", prior(u, "cac:AccountingSupplierParty", "<cac:Foo/><cac:Bar/>"))
write("extra-unknown-tail", u.replace("</ubl:Invoice>", "    <cac:Foo/><cac:Bar/>\n</ubl:Invoice>"))
write(
    "extra-known-tail",
    u.replace("</ubl:Invoice>", "    <cbc:IssueDate>2020-01-01</cbc:IssueDate>\n</ubl:Invoice>"),
)
write(
    "extra-children-different-parents",
    prior(
        prior(u, "cac:AccountingSupplierParty", "<cac:Foo/>"), "cac:PostalAddress", "<cac:Bar/>", 2
    ),
)
write("extra-same-child-different-parents", prior(u, "cac:PostalAddress", "<cac:Foo/>", 2))
write(
    "extra-in-unknown-parent",
    prior(
        u.replace("AccountingSupplierParty", "UnrecognizedSupplier"),
        "cac:PostalAddress",
        "<cac:Bar/>",
    ),
)
write(
    "extra-in-known-parent",
    prior(u.replace("AccountingSupplierParty", "SupplierParty"), "cac:PostalAddress", "<cac:Bar/>"),
)
write("missing-supplier", drop(u, "cac:AccountingSupplierParty"))
write("missing-issue-date", drop(u, "cbc:IssueDate"))
write("missing-end", drop(u, "cac:InvoiceLine", 0))
write("missing-end-nested", drop(u, "cbc:PayableAmount"))
write("missing-end-and-bad-date", drop(u, "cac:InvoiceLine", 0).replace("2016-04-04", "9999-15-99"))
write(
    "missing-end-and-wrong-child",
    drop(u, "cac:InvoiceLine", 0).replace("AccountingSupplierParty", "SupplierParty"),
)
write(
    "extra-with-later-invalid-date",
    prior(u, "cbc:ID", "<cac:Foo/>").replace("2016-04-04", "9999-15-99"),
)
write(
    "extra-with-later-invalid-date-and-missing-end",
    drop(prior(u, "cbc:ID", "<cac:Foo/>"), "cac:InvoiceLine", 0).replace(
        "2016-04-04", "9999-15-99"
    ),
)
write(
    "extra-in-totals-and-extra-in-lines",
    prior(prior(u, "cac:LegalMonetaryTotal", "<cac:X/>"), "cac:Price", "<cac:Y/>", 2),
)
write("extra-unknown-before-payment", prior(u, "cac:PaymentMeans", "<cac:Foo/>"))
write(
    "extra-known-before-payment",
    prior(u, "cac:PaymentMeans", "<cbc:IssueDate>2016-12-01</cbc:IssueDate>"),
)
write(
    "extra-not-allowed-after-last",
    u.replace("</cac:Price>", "    <cac:Foo/>\n        </cac:Price>", 1),
)
write(
    "extra-not-allowed-after-last-no-other-optional",
    u.replace("</cac:LegalMonetaryTotal>", "    <cac:Foo/>\n    </cac:LegalMonetaryTotal>", 1),
)
write(
    "extra-known-duplicate-date",
    prior(u, "cbc:IssueDate", "<cbc:IssueDate>2019-13-04</cbc:IssueDate>"),
)
write(
    "extra-same-duplicated-amount",
    prior(
        u,
        "cac:InvoicePeriod",
        '<cbc:LineExtensionAmount currencyID="EUR">25.00</cbc:LineExtensionAmount>',
    ),
)
write(
    "extra-child-plus-invalid-attribute",
    prior(u, "cac:AccountingSupplierParty", "<cac:Foo/>").replace(
        "<cbc:InvoicedQuantity ", '<cbc:InvoicedQuantity bad="yes" ', 1
    ),
)
write("bad-date-and-price", u.replace("2016-04-04", "9999-15-99").replace(">288.79<", ">x<"))
write("noninteger-amount-and-missing-currency", u.replace('currencyID="EUR">288.79', ">sdf"))
write(
    "bad-unknown-with-invalid-child",
    prior(
        u, "cac:AccountingSupplierParty", "<cac:Foo><cbc:IssueDate>BAD</cbc:IssueDate></cac:Foo>"
    ),
)
write(
    "bad-unknown-with-invalid-child-repeated",
    prior(
        u,
        "cac:AccountingSupplierParty",
        "<cac:Foo><cbc:IssueDate>BAD</cbc:IssueDate></cac:Foo>\n<cac:Bar><cbc:IssueDate>BAD</cbc:IssueDate></cac:Bar>",
    ),
)
write(
    "unknown-seller-and-buyer-cii",
    c.replace("SellerTradeParty", "UnknownSeller").replace("BuyerTradeParty", "UnknownBuyer"),
)
write("two-extra-children-cii", prior(c, "ram:SellerTradeParty", "<ram:Foo/>\n<ram:Bar/>"))
write(
    "extra-different-parents-cii",
    prior(
        prior(c, "ram:SellerTradeParty", "<ram:Foo/>"), "ram:PostalTradeAddress", "<ram:Bar/>", 2
    ),
)
write(
    "unknown-parent-and-nested-cii",
    prior(c.replace("SellerTradeParty", "UnknownSeller"), "ram:PostalTradeAddress", "<ram:Bar/>"),
)
write("missing-final-cii", drop(c, "ram:ApplicableHeaderTradeSettlement"))
write(
    "extra-final-cii",
    c.replace("</rsm:CrossIndustryInvoice>", "    <ram:Foo/>\n</rsm:CrossIndustryInvoice>"),
)
write(
    "missing-and-extra-final-cii",
    drop(c, "ram:ApplicableHeaderTradeSettlement").replace(
        "</rsm:CrossIndustryInvoice>", "    <ram:Foo/>\n</rsm:CrossIndustryInvoice>"
    ),
)

src = u
cases = {
    "empty": "<cac:PartyName/>",
    "wrong-node": "<cac:PartyName><cbc:Unknown/></cac:PartyName>",
    "wrong-first-good-second": "<cac:PartyName><cbc:Unknown/><cbc:Name>Good</cbc:Name></cac:PartyName>",
    "duplicate": "<cac:PartyName><cbc:Name>Good</cbc:Name><cbc:Name>Other</cbc:Name></cac:PartyName>",
    "end-extra": "<cac:PartyName><cbc:Name>Good</cbc:Name><cac:Bar/></cac:PartyName>",
    "end-extra-multiple": "<cac:PartyName><cbc:Name>Good</cbc:Name><cac:Bar/><cac:Foo/></cac:PartyName>",
    "extra-after-recovery": "<cac:PartyName><cac:Foo/><cbc:Name>Good</cbc:Name><cac:Bar/></cac:PartyName>",
    "wrong-followed-by-incomplete": "<cac:PartyName><cac:PartyName/></cac:PartyName>",
    "wrong-followed-by-wrong": "<cac:PartyName><cac:PartyName><cac:Foo/></cac:PartyName></cac:PartyName>",
    "text": "<cac:PartyName>Bad</cac:PartyName>",
    "text-unknown": "<cac:PartyName>Bad<cac:Foo/></cac:PartyName>",
    "unknown-text": "<cac:PartyName><cac:Foo/>Bad</cac:PartyName>",
    "double-text": "<cac:PartyName>Bad<cbc:Name>Good</cbc:Name>Bad</cac:PartyName>",
    "text-mixed-simple": "<cac:PartyName><cbc:Name>Good<cac:Foo/>Bad</cbc:Name></cac:PartyName>",
    "unknown-in-simple": "<cac:PartyName><cbc:Name><cac:Foo/></cbc:Name></cac:PartyName>",
    "day-invalid-child": "<cac:PartyName><cbc:IssueDate>2026-02-31</cbc:IssueDate></cac:PartyName>",
    "wrong-independent-parents": "<cac:PartyName><cbc:Name>Good</cbc:Name><cac:Bar/></cac:PartyName><cac:PartyName><cac:Foo/></cac:PartyName>",
}
for name, value in cases.items():
    xml = (
        src[: src.index("<cac:PartyName>")]
        + value
        + src[src.index("</cac:PartyName>") + len("</cac:PartyName>") :]
    )
    (inputs / (name + ".xml")).write_text(xml)

src = u
out = inputs
for typ, txt in [
    ("valid-leap", "2016-02-29"),
    ("invalid-leap", "2019-02-29"),
    ("invalid-dmy", "2016-13-40"),
    ("invalid-text", "foo"),
    ("invalid-empty", ""),
    ("invalid-wspace", "    2020-17-35   "),
    ("invalid-mixed", "abc    x"),
    ("invalid-date-time", "2021-11-21T11:14:17"),
    ("invalid-ws-multiline", "aaa\n  bbb"),
    ("invalid-zero", "0000-01-01"),
    ("invalid-day", "2022-12-32"),
]:
    (out / (typ + ".xml")).write_text(src.replace("2016-04-04", txt))
for typ, txt in [
    ("valid-decimal", "22.040"),
    ("bad-decimal", "foobar"),
    ("bad-decimal-separator", "22,04"),
    ("bad-decimal-empty", ""),
    ("bad-decimal-wspace", "   foobar   "),
]:
    (out / (typ + ".xml")).write_text(src.replace(">22.04<", ">" + txt + "<", 1))
(out / "multiple.xml").write_text(
    src.replace("2016-04-04", "2019-02-29")
    .replace(">22.04<", ">foo<", 1)
    .replace("2016-01-01", "2016-13-40")
    .replace("2016-12-31", "2016-01-32")
)
(out / "self-closing-date.xml").write_text(src.replace(">2016-04-04</cbc:IssueDate>", "/>"))
(out / "other-prefix-date.xml").write_text(
    src.replace(
        "cbc:IssueDate>2016-04-04</cbc:IssueDate>",
        'other:IssueDate xmlns:other="urn:oasis:names:specification:ubl:schema:xsd:CommonBasicComponents-2">2016-13-40</other:IssueDate>',
    )
)
(out / "invalid-date-entity.xml").write_text(src.replace("2016-04-04", "a&amp;b"))
(out / "missing-attr.xml").write_text(src.replace(' currencyID="EUR">22.04<', ">22.04<", 1))
(out / "missing-attr-invalid.xml").write_text(src.replace(' currencyID="EUR">22.04<', ">foo<", 1))
