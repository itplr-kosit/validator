"""Generate and verify all CLI and HTTP cases without a Rust source checkout."""

import csv
import subprocess
import sys
from hashlib import sha256
from pathlib import Path
from tempfile import TemporaryDirectory

here = Path(__file__).resolve().parent
benchmarks = here.parent.parent
example = benchmarks.parent / "src/test/resources/examples/assertions/ubl-0001.xml"
ref, dest = (Path(arg).resolve() for arg in sys.argv[1:])
suite = ref / "samples/instances"

with (here / "cases.csv").open() as stream:
    manifest = {row["file"]: row["sha256"] for row in csv.DictReader(stream)}
assert len(manifest) == len(set(manifest.values())) == 298
dest.mkdir(parents=True)


def collect(group, files):
    # The original runs used several overlapping input sets. Only retain the
    # first name for each distinct payload, as recorded in the manifest.
    for path in files:
        name = f"{group}-{path.name}"
        if name in manifest:
            data = path.read_bytes()
            if sha256(data).hexdigest() != manifest[name]:
                raise ValueError(f"{name} differs from the measured input")
            (dest / name).write_bytes(data)


collect("suite", suite.rglob("*.xml"))
collect("rust-examples", [example])
with TemporaryDirectory() as work:
    for group, script, source in (
        ("go-negatives", benchmarks / "mutations.py", suite),
        ("go-variants", benchmarks / "variants.py", suite),
        ("rust-probes", here / "probes.py", ref),
        ("rust-variants", here / "variants.py", ref),
        ("extra", here / "generate_extra.py", dest),
    ):
        generated = Path(work) / group
        subprocess.run([sys.executable, "-B", script, source, generated], check=True)
        collect(group, generated.glob("*.xml"))

missing = manifest.keys() - {p.name for p in dest.glob("*.xml")}
if missing:
    raise ValueError(f"Missing inputs: {sorted(missing)}")
print(f"Verified {len(manifest)} distinct inputs")
