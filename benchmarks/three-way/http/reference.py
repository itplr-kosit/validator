"""Generate and validate HTTP expectations with KoSIT's reference daemon."""

import hashlib
import json
import sys
from collections import Counter
from concurrent.futures import ThreadPoolExecutor
from contextlib import closing
from pathlib import Path
from urllib.parse import quote

import check

ref = Path(sys.argv[1]).resolve()
parity = Path(sys.argv[2]).resolve()
out = Path(sys.argv[3]).resolve()
out.mkdir(parents=True, exist_ok=True)
cases = check.reference(parity)
cfg = ref / "config/scenarios.xml"
assert hashlib.sha256(cfg.read_bytes()).hexdigest() == check.SCENARIO_HASH
jar = ref / "validator.jar"
assert (
    hashlib.sha256(jar.read_bytes()).hexdigest()
    == "799e64befca97d4080e03608c80b85dd5a5ecc5f4ae4f35d1116ec2855b9a7c9"
)


def send(item):
    name, payload, expected = item
    with closing(check.client(port)) as conn:
        conn.request(
            "POST",
            "/" + quote(name),
            payload,
            {"Content-Type": "application/xml", "Connection": "close"},
        )
        reply = conn.getresponse()
        data = reply.read()
        actual = dict(check.fields(data), status=reply.status)
        changes = {field for field in expected if expected[field] != actual[field]}
        (out / (name[:-4] + "-report.xml")).write_bytes(data)
        return name, actual["status"], sorted(changes)


with check.serve([ref / "jre/bin/java", "-jar", jar], cfg) as port:
    with ThreadPoolExecutor(max_workers=16) as pool:
        results = list(pool.map(send, cases))
statuses = {name: status for name, status, _ in results}
(out / "status.json").write_text(json.dumps(statuses, indent=2) + "\n")
print(
    json.dumps(
        dict(
            total=len(results),
            statuses=Counter(statuses.values()),
            differences={n: diff for n, s, diff in results if diff},
        ),
        indent=2,
    )
)
