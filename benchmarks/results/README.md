# Mixed invoice comparison

These measurements predate the [16-client follow-up](../concurrency/README.md).
The Go executable used here is identified by its hash in [summary.json](summary.json).

This comparison uses the [official KoSIT Validator 1.6.3 standalone JAR](https://github.com/itplr-kosit/validator/releases/tag/v1.6.3)
on Eclipse Temurin 21.0.13.1 and the standalone Go 1.27.5 build from this
checkout. Both use the same XRechnung 3.0.2 scenarios dated 2026-09-02.
The host ran Linux x86-64 on an Intel Xeon E5-2680 v4 with 16 logical CPUs
available. No custom JVM heap limit or Go garbage collection setting was used.

Go had higher median throughput and lower P95 latency at all four loads
against both Java configurations. Against default Java, Go processed
2.79–4.13 times as many invoices per second and cut P95 by 57–67%.
With eight clients, Go reached 242.54 invoices/s and 60.6 ms P95. Against
Java with TCP_NODELAY at that load, throughput was 57% higher and P95 was
49% lower.

Go delivered the first report in 0.369 seconds versus 10.242 seconds for
default Java. Go used 90.4% less peak memory and 89.4% less idle memory.
[The CLI comparison](../README.md#command-line) measures a separate workload
that starts a new process and writes files to disk.

## Throughput and latency

Each pair of columns shows throughput in invoices per second and P95
latency in milliseconds. Client count is the number of simultaneous requests.

| Clients | Java inv/s | Java P95 | Go inv/s | Go P95 | Java TCP_NODELAY inv/s | Java TCP_NODELAY P95 |
| ---: | ---: | ---: | ---: | ---: | ---: | ---: |
| 1 | 13.65 | 140.2 ms | 51.33 | 48.2 ms | 17.03 | 107.8 ms |
| 2 | 23.15 | 141.0 ms | 95.67 | 47.0 ms | 38.04 | 106.6 ms |
| 4 | 49.98 | 118.2 ms | 166.25 | 51.0 ms | 68.69 | 106.4 ms |
| 8 | 87.01 | 147.9 ms | 242.54 | 60.6 ms | 154.01 | 118.8 ms |

Throughput scaled by 4.72× in Go and 6.38× in default Java from one
client to eight. All 3,096 timed requests returned HTTP 200 and passed the
document hash, decision and message checks. Short runs varied. With eight
clients, Go ranged from 237.45 to 249.65 invoices/s. Java with TCP_NODELAY
ranged from 118.92 to 171.66 invoices/s.

### Effect of the Go changes

The [earlier measurements](baseline.json) and [request log](baseline.csv)
use the same input manifest, configuration, JAR and worker counts on this
machine. The two sets of runs took place at different times on a shared host.

| Clients | Earlier Go inv/s | Optimized Go inv/s | Earlier Go P95 | Optimized Go P95 |
| ---: | ---: | ---: | ---: | ---: |
| 1 | 7.68 | 51.33 | 248.0 ms | 48.2 ms |
| 2 | 14.22 | 95.67 | 284.5 ms | 47.0 ms |
| 4 | 25.71 | 166.25 | 298.4 ms | 51.0 ms |
| 8 | 42.31 | 242.54 | 340.5 ms | 60.6 ms |

The [optimized path](../../docs/go.md#xrechnung-execution) compiles recognized
rule modules once and indexes each invoice for rule selection and XPath
searches. Independent tests run in parallel. The report renderer builds the
document table in one traversal. It does not cache invoices or their results.
The specialization applies to the verified template versions. Measure other
configurations separately.

## Cold start and resident memory

| Metric | Java | Go | Java TCP_NODELAY |
| --- | ---: | ---: | ---: |
| Time until healthy | 9.570 s | 0.355 s | 9.217 s |
| Time until first invoice report | 10.242 s | 0.369 s | 9.826 s |
| Resident at readiness | 1,072.6 MiB | 86.0 MiB | 968.5 MiB |
| Idle after load | 1,306.5 MiB | 138.6 MiB | 1,482.0 MiB |
| Peak | 2,083.8 MiB | 200.6 MiB | 1,725.5 MiB |

## Correctness

All 194 invoice assessments agreed. The two validators accepted the 86
original examples, rejected 16 deliberately invalid cases, and accepted 49
of 92 additional variants. The variants cover namespace changes, invoice
lines, VAT categories, currencies, rounding boundaries, IBANs, payment
terms, attachments, Unicode and XML whitespace. The validators agreed on
33 acceptances where the report was marked invalid because the configured
recommendation tolerated the findings. Both malformed XML cases were
rejected and classified as processing errors.

| Compared per invoice | Matching results |
| --- | ---: |
| Acceptance decision | 194 / 194 |
| Normalized final and intermediate XML documents | 388 / 388 |
| Standalone XHTML files, byte comparison after time normalization | 194 / 194 |
| Fired Schematron rule records | 25,398 / 25,398 |
| Schematron findings, including ID, location, flag and role | 367 / 367 |
| Final messages, including code, location and effective severity | 381 / 381 |

The 367 findings covered 64 distinct rule IDs. Their source flags were 186
fatal, 50 warning and 131 information. The final reports contained 200 errors,
50 warnings and 131 informational messages across 69 codes, including 12
schema diagnostics and two malformed XML diagnostics. The comparison preserves
order and duplicates. [The audit](parity.json) lists counts by rule ID and
final code.

The CLI comparison checked exit status, schema and Schematron outcomes,
and document hashes. XML comparisons ignore run timestamps and their formatted
display values, lexical prefixes, namespace declaration placement and attribute
order. Matching this corpus does not guarantee identical results on every
schema or custom stylesheet.

The optional Go tests also ran 362 pairs of compiled and original rule
transforms on the schema-valid inputs. They checked fired rules, findings
and serialized SVRL without the automatic fallback. For the report tests,
Helium's general XPath engine treats nonbreaking spaces as separators.
The optimized renderer uses XML whitespace rules, as Saxon does. For the two
affected rounding messages the test also evaluates an explicit XML whitespace
expression. The comparison with official Java used the unmodified stylesheets.

## How the measurements work

* Each server has eight request workers. The client uses synchronous HTTP
  requests over persistent loopback connections with one outstanding request
  per connection. It replaces a completed request immediately while work remains.
  The two validators run one at a time. The machine is shared, so the results
  include variation from unrelated work.
* Each round starts a new process per engine and rotates the order of the
  engines. Startup runs from process launch until a successful health response,
  polled at 10 ms intervals. First report runs from launch through receipt of
  the complete first UBL report, including that health check. The filesystem
  cache is left intact.
* After the cold request each server warms up on all 86 original examples.
  Each load level then processes the entire corpus once per round. It contains
  45 UBL and 41 CII documents, ranging from 4,014 to 435,824 bytes. Input
  bytes are read into memory before timing. The first invoice is always
  `01.01a-INVOICE_ubl.xml`. The remaining order is shuffled identically for
  all engines in the round. The 108 generated cases are confined to the
  correctness audit.
* Time runs from sending the request until the complete response is read.
  This includes the HTTP stack, queuing in the server and report transfer.
  Throughput divides the number of reports by the interval from the first
  request to the last response. Each response is checked outside the timed
  interval for its document hash, HTTP status, decision and message details.
* Throughput, cold timings and memory are medians across three runs. P95
  is the nearest-rank 95th percentile of the 258 individual latencies for
  each engine and load level. It is not the average of three percentiles.
* Memory is the Linux process resident set in MiB, including shared pages.
  Ready memory is sampled before the first invoice. Idle memory is sampled
  after closing all clients and waiting five seconds with no requests. Peak
  uses the process high-water mark over startup, warmup and the load sweep.
  The benchmark does not force garbage collection or include the client.
* The Java TCP_NODELAY run uses the same official JAR and enables
  `-Dsun.net.httpserver.nodelay=true`. Go enables this option by default.
  This additional measurement shows how TCP buffering can affect HTTP
  latency. The primary comparison uses each implementation's defaults.

## Reproduce

See the [reference inputs and checksums](../README.md#reproduce-the-checks).
From the repository root, set `jar`, `cfg`, `inputs`, `negative` and `variants` as shown
there. Use Python 3.11 or newer on Linux. All Python commands accept `--java`
to select a particular Java installation.

```sh
make build
mkdir -p target/comparison
python3 benchmarks/parity.py --jar "$jar" --go ./validator -s "$cfg" \
    --output target/comparison/parity.json "$inputs" "$negative" "$variants"
python3 benchmarks/compare.py --jar "$jar" --go ./validator -s "$cfg" \
    -n 1 --html "$inputs" "$negative" "$variants"
python3 benchmarks/invoices.py --jar "$jar" --go ./validator -s "$cfg" \
    --also-nodelay --require-faster --output target/comparison "$inputs"
```

The optional `--require-faster` check exits unsuccessfully if Go fails to
beat any included Java setting on either median throughput or pooled P95 at
any load level. It retains all measurements for inspection.

[Summary and individual runs](summary.json) include hashes of the executables,
scenario file and input manifest. [Measured requests](samples.csv) list
the round, engine, concurrent clients, filename, HTTP status and latency.
