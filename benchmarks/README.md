# Comparison with Java 1.6.3

Start with the [Go, Rust and Java comparison](three-way/README.md) for the
final measurements, the 298-input correctness audit and the scripts to
repeat both checks. The earlier experiments below used different workloads
and warm-up schedules. Compare implementations within the same experiment.

The [16-client follow-up](concurrency/README.md) compares the Go optimizations
with earlier Go and Rust builds on fresh and persistent HTTP connections.
It also checks the five corrected schema diagnostics against Java.

The [mixed invoice comparison](results/README.md) measures cold startup,
throughput and P95 latency at 1, 2, 4 and 8 concurrent requests, and idle
and peak process memory. It includes a rule-by-rule correctness audit against
the official KoSIT release. The single-input HTTP tests below use one worker
and a repeated document, so their rates describe a different workload.

The baseline is the KoSIT Validator 1.6.3 standalone JAR on Eclipse Temurin
21.0.13.1. The source at the start of this port has the same Java code as
that release and a newer Maven snapshot version. The Go engine identifies
itself as 1.6.3 in the report to preserve the value read by stylesheets.

Measurements used Linux amd64, an Intel Xeon E5-2680 v4 host with 16 logical
CPUs available, and Go 1.27.5. Both implementations read the same files on
the same machine. The Go executable was built with `make build`. Results
depend on the processor, workload, JVM warmup, garbage collection and network.

## Command line

The current build processed the full set of 194 UBL and CII cases in
1.426 seconds. Official Java took 17.545 seconds in the same paired run
(12.31×). Both processes loaded the configuration, validated the inputs
and exported final XML, intermediate XML and standalone XHTML. The comparison
checked all 582 files outside the timed interval. For a repeated comparison
of startup time and resident memory, use the [three-round HTTP measurements](results/README.md).

<details>
<summary>Earlier CLI measurements before the invoice optimizations</summary>

Each sample starts a new process. Elapsed time includes loading scenarios,
compiling schemas and stylesheets, checking all documents, writing final
and intermediate XML to a new directory, and exiting. The runner alternates
which program runs first. The filesystem cache is not cleared. Comparisons
run outside the timed interval. Times are medians, with ratios calculated
before rounding.

| Workload | Paired runs | Java | Go | Java time / Go time |
| --- | ---: | ---: | ---: | ---: |
| One simple example | 5 | 2.544 s | 0.039 s | 64.56× |
| All 10 repository examples in the simple configuration | 5 | 2.622 s | 0.048 s | 54.84× |
| One XRechnung UBL invoice | 3 | 10.157 s | 0.397 s | 25.57× |
| All 86 XRechnung examples | 3 | 13.381 s | 2.496 s | 5.36× |
| 16 deliberately invalid XRechnung documents | 3 | 10.640 s | 0.524 s | 20.31× |

These earlier CLI timings preceded the fix for namespace placement in imported
stylesheets. A further paired run with that fix and standalone XHTML output
enabled processed all 102 invoice cases in 2.690 s with Go and 14.724 s with
Java (5.47×). The peak memory measurements below use that earlier build.

The largest gains come on small batches where process and configuration
startup are a large part of total time. The executable loads its embedded
framework schemas on demand. It shares compiled resources across scenarios,
runs independent rule sets concurrently and processes multiple documents
at once. It does not cache completed validation results.

### Peak memory

GNU time measured each validator process separately in three additional
paired runs. These are medians of the peak resident set size. Other builds
were active on this shared host during the memory measurements, so their
elapsed times are excluded from the timing table above.

| Workload | Java | Go | Reduction |
| --- | ---: | ---: | ---: |
| One UBL invoice | 875.5 MiB | 95.5 MiB | 89.1% |
| 86 invoices | 1,496.2 MiB | 267.8 MiB | 82.1% |

</details>

## HTTP service

The HTTP benchmark sends sequential POST requests over one persistent
loopback connection. Each server runs with one request worker (`-T 1`).
The timer includes sending XML and reading the complete response. Server
startup, an initial probe and warmup requests are excluded. Both the first
and last reports are compared after timestamp normalization. Every request
must return the same status and XML content type.

Go enables TCP_NODELAY by default. Delayed acknowledgements on the JDK
server can dominate short requests. The second Java measurement enables
`-Dsun.net.httpserver.nodelay=true` to show the impact of that setting.

| Workload | Runtime | Requests/s | Median | 95th percentile |
| --- | --- | ---: | ---: | ---: |
| UBL invoice | Java | 13.92 | 70.06 ms | 82.96 ms |
| UBL invoice | Java with TCP_NODELAY | 53.99 | 17.03 ms | 27.23 ms |
| UBL invoice | Go | 90.79 | 10.34 ms | 15.21 ms |

The UBL test used 100 warmup and 300 timed requests per process. These are
single runs with the same invoice. Compared with Java with TCP_NODELAY, Go
processed 68% more requests per second and reduced P95 by 44%. Before the
optimizations, Go handled 12.87 requests/s with P95 of 89.88 ms. The
[mixed invoice comparison](results/README.md) includes the larger set of
documents, concurrent load, process memory and multiple trials.

## Compatibility checks

The comparison uses 204 distinct inputs. These comprise 10 repository
examples, 86 documents from the XRechnung 3.0 test suite, 16 negative
examples and 92 additional invoice variants. The generated inputs cover
currency and rounding, VAT categories, payment terms, attachments, XML
namespaces, different line positions, missing data and malformed XML.

* All 204 schema, Schematron and acceptance decisions agreed. The CLI
  runner also checks process exit status, summary counts and output names.
* All 408 XML files agreed, including document hashes, diagnostics,
  assertion IDs and locations, scenario metadata and embedded XHTML.
  The comparison uses expanded XML names. It preserves element order,
  text, whitespace, comments and processing instructions inside the document
  element. It ignores namespace declaration placement, lexical prefixes,
  attribute order, the validation timestamp and its formatted display value.
* With `--html`, all 196 standalone XHTML files agreed byte for byte
  after replacing the run timestamp and the display value derived from it.
  The two simple examples and all 194 invoice cases were checked.
* The HTTP checks matched 41 status codes, media types and response bodies,
  including health, configuration, GUI, disabled GUI, malformed input, missing
  and multipart content types, method handling and URL-derived names. Memory
  counters and timestamps are dynamic. Non-XML bodies are compared as bytes.

### Limits

This is evidence for the tested configurations. It cannot prove universal
compatibility with Saxon, Xerces or every custom scenario. The Go API
uses Go types. Java integrations that use Saxon classes, custom JVM extension
functions or JAXP providers need migration. Keep the Java library available
for those callers during migration.

The Go engines target XML 1.0 and XSD 1.0. XML 1.1, unusual schema constructs,
engine-specific extensions, parser diagnostics, stack traces and log output
can differ. XML consumers should compare expanded names. The resource
resolver blocks symlink escapes in its default mode and disallows secondary
stylesheet output files. The daemon reproduces 1.6 behavior even for a
missing Content-Type header (HTTP 500) and the original GUI's UTF-8 conversion
of PNG bytes. Only Linux amd64 was exercised at runtime.

## Reproduce the checks

The runners require Python 3.11 or newer and use only its standard library.
To compare the bundled
examples and HTTP routes, supply the standalone JAR from the
[validator releases](https://github.com/itplr-kosit/validator/releases/tag/v1.6.3).

```sh
jar=/path/to/validator-1.6.3-standalone.jar
make compare JAR="$jar"
python3 benchmarks/compare.py --jar "$jar" --go ./validator -n 5 \
    src/test/resources/examples/simple/input/simple.xml
python3 benchmarks/compare.py --jar "$jar" --go ./validator -n 5
python3 benchmarks/daemon.py --jar "$jar" --go ./validator --also-nodelay
```

For invoice checks, extract the [XRechnung configuration](https://github.com/itplr-kosit/validator-configuration-xrechnung/releases)
and the [test suite](https://github.com/itplr-kosit/xrechnung-testsuite/releases)
into separate directories. These measurements use configuration 3.0.2
with scenario date 2026-09-02 and test suite changelog date 2026-08-31.
Both sets of additional cases are generated locally.

```sh
cfg=/path/to/config/scenarios.xml
inputs=/path/to/testsuite/instances
invoice="$inputs/standard/01.01a-INVOICE_ubl.xml"
negative=$(mktemp -d)/invalid
variants=$(mktemp -d)/variants
python3 benchmarks/mutations.py "$inputs" "$negative"
python3 benchmarks/variants.py "$inputs" "$variants"
for workload in "$invoice" "$inputs" "$negative"; do
    python3 benchmarks/compare.py --jar "$jar" --go ./validator -s "$cfg" "$workload"
done
python3 benchmarks/compare.py --jar "$jar" --go ./validator -n 1 --html -s "$cfg" "$inputs" "$negative" "$variants"
python3 benchmarks/daemon.py --jar "$jar" --go ./validator --also-nodelay \
    -s "$cfg" --input "$invoice" --warmup 100 -n 300
```

For Linux systems with GNU time, add `--rss` to `compare.py` to measure
the median peak resident memory of each process. Pass `--java /path/to/java`
to either runner to choose a JVM. Use `-r` if the resources are located
outside the scenario directory. The Go tests can run concurrent batches of
the same documents under the race detector. The Go benchmark loads the
configuration and source documents before timing validation.

```sh
KOSIT_SCENARIOS="$cfg" KOSIT_INPUTS="$inputs" \
    go test -race -run=TestRepositoryBatch .
for cases in "$inputs" "$negative" "$variants"; do
    KOSIT_SCENARIOS="$cfg" KOSIT_INPUTS="$cases" \
        go test -count=1 -run='^TestRepository(Schematron|Report)Parity$' .
done
KOSIT_SCENARIOS="$cfg" KOSIT_INPUTS="$inputs" \
    go test -run='^$' -bench=BenchmarkRepository -benchmem .
```

| Reference input | SHA-256 |
| --- | --- |
| Java standalone JAR | `799e64befca97d4080e03608c80b85dd5a5ecc5f4ae4f35d1116ec2855b9a7c9` |
| XRechnung configuration ZIP | `2530cd107c414511c5d0462ec10f886910395abfca820db82e83d70bf01221a8` |
| XRechnung test suite ZIP | `1e81ef7563e0fa04c0e0b0631318a7e0843a3c0beb57d83ef95ac0c4a095e3d7` |
