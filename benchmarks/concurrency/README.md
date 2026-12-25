# XRechnung concurrency and diagnostic parity

The new Go executable exceeded the recorded Rust throughput and reduced
P95 latency at all five client counts with both connection modes. The
earlier Go and Rust builds ran together in a previous comparison. This
follow-up measured Go separately on the same host, using the same corpus,
driver, load order and settings. The figures describe this workload.
Individual batches varied.

## Throughput and latency

Each cell gives median invoices per second and pooled P95 in milliseconds.
The rate is the median of four complete batch rates. P95 uses nearest
rank over all measured requests for each row and mode.

| New connection per invoice | Updated Go | Earlier Go | Earlier Rust |
| ---: | ---: | ---: | ---: |
| 1 client | 75.4 / 28.1 | 49.5 / 43.2 | 31.0 / 61.6 |
| 2 clients | 142.1 / 29.5 | 93.5 / 45.2 | 62.2 / 62.0 |
| 4 clients | 261.3 / 31.1 | 166.8 / 49.7 | 119.9 / 62.7 |
| 8 clients | 406.2 / 39.6 | 248.8 / 62.0 | 223.5 / 68.9 |
| 16 clients | 495.4 / 69.4 | 270.3 / 113.8 | 358.4 / 79.6 |

| Persistent connection per client | Updated Go | Earlier Go | Earlier Rust |
| ---: | ---: | ---: | ---: |
| 1 client | 79.9 / 28.2 | 50.4 / 42.1 | 17.9 / 72.6 |
| 2 clients | 147.2 / 29.3 | 89.1 / 49.8 | 35.7 / 75.4 |
| 4 clients | 263.7 / 32.5 | 168.5 / 56.3 | 70.7 / 74.6 |
| 8 clients | 453.8 / 38.5 | 250.2 / 62.7 | 122.0 / 78.3 |
| 16 clients | 525.1 / 61.7 | 265.6 / 118.4 | 250.7 / 86.9 |

The four fresh-connection batches at 16 clients ranged from 363.7 to
521.1 invoices/s. Three had P95 close to 60 ms and one reached 93.0 ms.
With persistent connections, the range was 499.1–546.1 invoices/s and
59.4–62.8 ms P95. All batches are included.

## Startup and resident memory

| Median over four launches | Updated Go | Earlier Go | Earlier Rust |
| --- | ---: | ---: | ---: |
| Launch to HTTP health check | 356.9 ms | 370.1 ms | 1,853.5 ms |
| Launch to complete first report | 366.1 ms | 383.7 ms | 1,880.8 ms |
| Idle two seconds after first report | 88.8 MiB | 88.9 MiB | 133.9 MiB |
| Idle three seconds after final load | 149.0 MiB | 151.8 MiB | 293.5 MiB |
| Peak working set | 223.4 MiB | 237.5 MiB | 368.9 MiB |

The maximum observed Go process peak was 227.5 MiB. Memory comes from
Linux VmRSS and VmHWM. Startup includes reading and compiling the
configuration with a warm OS file cache. Each process received the same
small UBL invoice first.

## Correctness

The official KoSIT Validator 1.6.3 reports matched Go on the 286-input
combined corpus and all 12 additional schema regression cases. All 596 XML
files matched after accounting for timestamps, namespace prefixes in markup
and XML serialization. The comparison preserves element order, repeated
messages, text including whitespace, attributes and source coordinates.

- 149 accepted and 149 rejected, with matching validity flags.
- 27,443 ordered fired rules and 404 findings across 67 rule IDs.
- 578 report messages, including 172 schema diagnostics and two malformed
  XML errors. The combined corpus covers 52 severity overrides.
- The four end-of-content diagnostics now retain the input QName.
  The multiline diagnostic preserves whitespace. Extra cases include aliases,
  local namespace declarations, default namespaces, tabs and line breaks.

The [audit](parity.json) gives separate counts for the two suites.
This establishes agreement on those inputs. Other documents and custom
stylesheets can exercise different paths.

## Protocol and evidence

Go 1.27.5 ran on Linux amd64 with 16 logical CPUs on an Intel Xeon E5-2680 v4.
The earlier Rust 1.6.4-dev executable used native CPU tuning and profile-guided
optimization. The configuration was XRechnung 3.0.2 dated 2026-09-02.
[Environment and input hashes](environment.json) and [executable hashes and
measurements](summary.json) identify the exact inputs and builds.

The daemon ran on loopback with `-D -G -T 16`. Before timing, each process
validated the full 86-invoice suite once in each connection mode. The driver
then sent shuffled passes of 45 UBL and 41 CII documents, twice at 1, 2 and
4 clients and four times at 8 and 16 clients. Each of the 9,632 timed
requests included upload, validation, report generation and reading the
entire response. Fresh connections included connection setup. All responses
passed HTTP status, document digest, validity, acceptance, code and severity
checks against the Java reports. Checks ran outside the timed interval.

The [request samples](requests.csv), [batch rates](batches.csv) and
[process readings](processes.csv) contain all four rounds. The
[implementation notes](../../docs/go.md#xrechnung-execution) explain the
optimized XPath and report generation paths. Every invoice is validated
independently. The general evaluator handles custom stylesheets.

To repeat the Go measurements, prepare a directory `$ref` with the official
JAR, a Java runtime, the configuration and the original 86 invoices.
From the checkout root, use a fresh output directory and run the following
commands on Linux with Python 3.11 or newer.

```sh
make build
mkdir -p "$ref/java-suite"
find "$ref/samples/instances" -name '*.xml' -print0 | \
    xargs -0 "$ref/jre/bin/java" -jar "$ref/validator.jar" \
      -s "$ref/config/scenarios.xml" -o "$ref/java-suite"
python3 benchmarks/concurrency/run.py "$ref" ./validator target/concurrency
KOSIT_SCENARIOS="$ref/config/scenarios.xml" KOSIT_INPUTS="$ref/samples/instances" \
    go test -count=1 -run '^TestRepository(Schematron|Report|CheckReport)Parity$' .
```

For a new correctness run, pass one of the case directories as `$inputs`.

```sh
python3 benchmarks/parity.py --java "$ref/jre/bin/java" --jar "$ref/validator.jar" \
    --go ./validator -s "$ref/config/scenarios.xml" "$inputs"
```

## Direct comparison with Java 1.6.3

The [Java comparison driver](../invoices.py) ran the exact same Go executable
and the KoSIT standalone JAR on Temurin 21.0.13.1. This is a separate
experiment with 16 workers, the default UI setting, persistent connections
and one pass of the 86 invoices per load after warmup. A second workload
overlapped the first Java round. The table uses rounds two and three, with
one round starting each engine first. The third round was restarted after
an interruption before both engines had finished. The [full results](java-summary.json)
and [request log](java-samples.csv) include all three complete pairs. Go
won on throughput and P95 at each load with and without round one.

| Clients | Go invoices/s | Java invoices/s | Go P95 (ms) | Java P95 (ms) |
| ---: | ---: | ---: | ---: | ---: |
| 1 | 77.9 | 13.7 | 28.0 | 99.2 |
| 2 | 147.2 | 25.1 | 29.4 | 114.9 |
| 4 | 256.0 | 48.1 | 31.8 | 138.3 |
| 8 | 420.7 | 88.2 | 38.9 | 142.0 |
| 16 | 416.3 | 160.9 | 81.5 | 161.8 |

The median time from process launch to the complete first report was
379.4 ms for Go and 9,688.3 ms for Java. Five seconds after load, median
idle RSS was 139.5 MiB for Go and 1,453.9 MiB for Java. Median peak RSS
was 213.4 MiB and 1,946.1 MiB respectively. The 16-client Go batches
ranged from 334.5 to 498.1 invoices/s across the two rounds. Short
batches of 86 invoices are sensitive to pauses and invoice order.

```sh
python3 benchmarks/invoices.py --java "$ref/jre/bin/java" --jar "$ref/validator.jar" \
    --go ./validator -s "$ref/config/scenarios.xml" --levels 1 2 4 8 16 \
    --rounds 3 --require-faster --output target/java-comparison "$ref/samples/instances"
```
