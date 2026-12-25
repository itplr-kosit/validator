# XRechnung performance and compatibility across Go, Rust and Java

On the measured host, Go had the highest throughput and lowest P95 latency at
every tested load. It also started fastest and used the least resident memory.
Both ports matched the official Java validator on decisions, rule IDs and
severity levels for 298 distinct inputs. Rust reported different XML Schema
positions over HTTP for 94 of those inputs.

These results describe three specific builds and a single configuration.
The performance workload includes only accepted invoices. The Go engine
specializes the verified XRechnung rules. The Rust prototype used CPU-specific
code generation and profile-guided optimization. The Java baseline ran with
default JVM and HTTP settings. The measurements do not establish compatibility
with arbitrary schemas or stylesheets.

## Throughput and warm latency

Each rate is the median of three batch rates. P95 is the nearest-rank 95th
percentile of all request latencies at that load in that connection mode.
Latency starts before the client sends the invoice and ends after it reads
the full XML report. It includes TCP setup for fresh connections.

### New connection per invoice

| Clients | Go inv/s | Rust inv/s | Java inv/s | Go P95 (ms) | Rust P95 (ms) | Java P95 (ms) |
| ---: | ---: | ---: | ---: | ---: | ---: | ---: |
| 1 | **67.8** | 31.1 | 21.1 | **32.2** | 63.4 | 92.7 |
| 2 | **143.7** | 62.1 | 44.5 | **29.8** | 61.1 | 91.2 |
| 4 | **256.0** | 121.8 | 84.3 | **32.7** | 62.9 | 96.2 |
| 8 | **410.1** | 230.2 | 177.0 | **38.8** | 66.4 | 89.8 |
| 16 | **498.3** | 375.3 | 331.4 | **62.4** | 77.1 | 89.7 |

At 16 clients the observed rates across the three rounds were 466.9–506.3 invoices/s for Go, 354.9–413.0 invoices/s for Rust, 318.1–394.5 invoices/s for Java.

### One persistent connection per client

| Clients | Go inv/s | Rust inv/s | Java inv/s | Go P95 (ms) | Rust P95 (ms) | Java P95 (ms) |
| ---: | ---: | ---: | ---: | ---: | ---: | ---: |
| 1 | **77.9** | 17.7 | 14.5 | **27.7** | 75.9 | 95.0 |
| 2 | **153.1** | 34.7 | 28.9 | **28.9** | 78.0 | 96.1 |
| 4 | **267.1** | 71.5 | 56.8 | **31.3** | 72.3 | 94.7 |
| 8 | **450.3** | 140.8 | 111.8 | **36.7** | 77.1 | 106.7 |
| 16 | **509.1** | 252.2 | 202.5 | **68.5** | 87.7 | 129.0 |

At 16 clients the observed rates across the three rounds were 419.2–542.7 invoices/s for Go, 247.1–254.4 invoices/s for Rust, 185.5–222.8 invoices/s for Java.

## Concurrency

At 16 clients, Go sustained the highest absolute throughput in both connection modes. The table compares its median rate and pooled P95 with each other validator.

| Connection | Compared with | Go throughput ratio | Go P95 |
| --- | --- | ---: | ---: |
| New connection | Rust | 1.33× | 19.1% lower |
| New connection | Java | 1.50× | 30.5% lower |
| Keep-alive | Rust | 2.02× | 21.8% lower |
| Keep-alive | Java | 2.51× | 46.9% lower |

Java had the largest relative increase with new connections. Rust had the largest with keep-alive. The next table divides the 16-client throughput by each validator’s own one-client throughput. A slower single-client result can produce a larger ratio.

| Connection | Go | Rust | Java |
| --- | ---: | ---: | ---: |
| New connection | 7.35× | 12.08× | 15.67× |
| Keep-alive | 6.53× | 14.22× | 14.01× |

## Cold start and resident memory

| Measure | Go | Rust | Java |
| --- | ---: | ---: | ---: |
| Ready (ms) | **376.2** | 1910.8 | 9222.6 |
| Complete first report (ms) | **385.9** | 1939.5 | 9876.5 |
| Idle after first report (MiB) | **89.5** | 132.0 | 1066.4 |
| Idle after load (MiB) | **142.3** | 283.1 | 1950.9 |
| Median peak (MiB) | **220.4** | 344.0 | 1980.0 |
| Highest observed peak (MiB) | **224.1** | 366.9 | 2732.4 |

These are medians over three fresh process launches, except for the highest observed peak. Cold start ran from launch to a successful health response, polling every 5 ms while the OS file cache stayed warm. Time to first report includes startup and validating the same small UBL invoice. Linux VmRSS was read two seconds after that report and three seconds after the last load. VmHWM records the process peak. Idle RSS can change as a runtime reclaims memory.

## Correctness against KoSIT Validator 1.6.3

The CLI comparison includes malformed XML, warning overrides, namespace
prefixes and whitespace in schema errors. Each engine accepted 149 and
rejected 149. The audit preserves order and duplicates.

| Compared with Java | Go matches | Rust matches |
| --- | ---: | ---: |
| Decision and validity | 298/298 | 298/298 |
| Fired rules | 27,443/27,443 | 27,443/27,443 |
| Schematron findings across 67 rule IDs, including flags, roles and locations | 404/404 | 404/404 |
| Message codes and severity levels | 578/578 | 578/578 |
| Schema diagnostic text, severity and position | 172/172 | 172/172 |

The 578 messages comprised 404 Schematron findings, 172 schema errors and
two XML processing errors. The configuration changed 52 severities. The
raw counts were 367 errors, 63 warnings and 148 informational messages.
The effective counts were 331, 82 and 165 respectively. The five earlier
differences in Go schema wording did not recur.

The HTTP check used the Java daemon as the reference. Each port processed
the same 298 inputs twice with 16 clients, once per connection mode. Both
matched all 596 statuses, decisions, message codes and severity levels.
Each pass returned 149 HTTP 200, 147 HTTP 406 and two HTTP 422 responses.

**Diagnostic positions depend on the interface.** Java returned different
positions over HTTP and CLI for all 172 schema errors. Go matched each
interface. Rust returned the CLI positions in both modes. Its HTTP reports
differed from Java on 172 line numbers and 12 column numbers across 94 inputs,
with identical diagnostic text. Including positions, Go matched all compared
fields for 298/298 inputs per mode and Rust for 204/298.

See the [CLI totals](parity/summary.json), [input hashes and decisions](parity/cases.csv),
[message codes and severity counts](parity/diagnostics.csv), [HTTP totals](http/summary.json)
and [coordinates for every schema error](http/positions.csv).

## Measurement protocol

- One daemon at a time ran on the same shared Linux x86-64 VM with 16 logical
  CPUs on an Intel Xeon E5-2680 v4. The validators used 16 workers,
  loopback HTTP, no GUI and XRechnung 3.0.2 scenarios dated 2026-09-02.
- The builds were Go 1.27.5, experimental Rust validator 1.6.4-dev and
  official KoSIT Validator 1.6.3 on Eclipse Temurin 21.0.13.1+2.
  Each engine ran first, second and third once. Client counts and connection
  order varied between rounds. Each engine received the same shuffled
  sequence within a round.
- Each launch warmed up with six batches of 86 examples at eight clients,
  alternating connection modes. The workload contained 45 UBL and 41 CII
  invoices. Startup and warm-up requests were excluded from timed batches.
- Each timed batch made two passes at 1, 2 and 4 clients and four passes at
  8 and 16 clients. Each engine and mode contributed 516 requests per
  lighter load and 1,032 per heavier load, totaling 21,672. Each client
  submitted its next invoice after reading the previous response. Batch time
  ran from the first request start to the last response.
- Every response passed HTTP status and connection checks. After each batch,
  the runner verified input hashes, validity, acceptance, message codes and
  levels against Java reports. Only three rounds were measured on one host.
  The observed ranges illustrate run-to-run variation.

## Recompute the published numbers

Run `python3 benchmarks/three-way/summarize.py` from the repository root.
It checks the [summary](results/summary.json) against the [process measurements](results/processes.csv),
[batch measurements](results/batches.csv) and [request times](results/timings.csv).
The latter stores one space-separated list of milliseconds per batch.
The [environment record](results/environment.json) includes the launch order,
executable hashes, scenarios hash and all 86 sample hashes.

## Run a new comparison

Use Linux, Bash and Python 3.11 or later with assertions enabled. Follow the
[reference setup and archive hashes](../README.md) for the standalone JAR,
configuration and XRechnung test suite with changelog date 2026-08-31.
Set `ref` to an absolute directory containing `validator.jar`, `jre/bin/java`,
`jre/release`, `config/scenarios.xml` with resources and `samples/instances`.

The Rust prototype is separate and its executable is not distributed here.
The commands below compare Java and Go. To run all three, set `rust` to an
absolute path to a compatible Rust validator executable before running the
scripts. All input generators are included in this repository.

```sh
make build
suite=benchmarks/three-way
out=$(mktemp -d)
rust=${rust:--}
mkdir -p "$ref/java-suite"
find "$ref/samples/instances" -name '*.xml' -print0 | \
    xargs -0 "$ref/jre/bin/java" -jar "$ref/validator.jar" \
        -s "$ref/config/scenarios.xml" -o "$ref/java-suite"
python3 "$suite/bench.py" "$ref" ./validator "$rust" "$out/performance"
python3 "$suite/summarize.py" "$out/performance"
bash "$suite/check.sh" "$ref" ./validator "$rust" "$out/correctness"
```

The correctness script verifies all 298 input hashes, generates CLI reports
and obtains HTTP expectations from Java. It exits nonzero on any discrepancy,
including the observed Rust position differences. For that run, inspect
`$out/correctness/http/summary.json` and `$out/correctness/http/positions.csv`.
Generated reports can contain the full invoices. Keep the output directory
outside the repository.
