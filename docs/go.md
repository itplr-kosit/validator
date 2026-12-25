# KoSIT Validator in Go

The Go implementation runs the [1.x scenario format](configurations.md) with
a native XML Schema validator and Go implementations of XPath and XSLT. It
embeds the framework schemas and the prebuilt daemon UI. You supply the
validation configuration, schema files, compiled Schematron stylesheets and
report stylesheet for the document formats you use.

## Build and run

Go 1.27 or newer is required. From the repository root, run `make build` or
`CGO_ENABLED=0 go build -trimpath -o validator ./cmd/validator`. Copy the
executable and your configuration to the target machine. There is no runtime
dependency on a JAR, Java, Python or a Go installation.

```sh
sample=src/test/resources/examples/simple
mkdir -p target/reports
./validator -s "$sample/scenarios.xml" -r "$sample/repository" \
    --serialize-report-input -h -o target/reports "$sample/input/simple.xml"
```

This writes the final XML report, the XML passed to the report stylesheet and
any XHTML reports in the output directory. With a configuration that uses
paths relative to its own directory, omit `-r`. Multiple configurations can
be paired using `-s name=path -r name=directory`. Use `./validator --help` for
all options including `-p` to print reports and `-c` for XPath assertions.

A normal batch returns the number of rejected documents as its exit status,
subject to the operating system's exit code range. An assertion suite can
expect rejection. If all executed assertions pass, the command succeeds.
Validation runs concurrently with a bounded number of pending results. Writes
follow input order, including when output filenames collide.

## Embed the library

The module uses the upstream path `github.com/itplr-kosit/validator`.
To test an unreleased checkout from another Go module, point that module
at your local copy. Replace the path below with the checkout's absolute path.

```sh
go mod edit -replace=github.com/itplr-kosit/validator=/absolute/path/to/checkout
go get github.com/itplr-kosit/validator
```

Load the configuration once and reuse it. The paths in this example are
relative to the validator repository root.

```go
package main

import (
    "fmt"
    "log"
    "os"

    "github.com/itplr-kosit/validator"
)

func main() {
    v, err := validator.Load(validator.Config{
        Scenarios: "src/test/resources/examples/simple/scenarios-with-relative-paths.xml",
    })
    if err != nil {
        log.Fatal(err)
    }
    result, err := v.CheckFile("src/test/resources/examples/simple/input/simple.xml")
    if err != nil {
        log.Fatal(err)
    }
    fmt.Println(result.Scenario, result.Recommendation)
    if !result.IsProcessingSuccessful() {
        log.Fatal(result.ProcessingErrors)
    }
    if err := os.WriteFile("report.xml", result.Report, 0644); err != nil {
        log.Fatal(err)
    }
}
```

A validator can be used concurrently. Each configuration compiles its unique
schema sets and stylesheets once. A document needs exactly one matching
scenario. Otherwise the first configuration supplies the fallback report.
Schema validation runs first. If it succeeds, the independent Schematron
stylesheets run concurrently and their results retain configuration order.

| Input or operation | Go API |
| --- | --- |
| Local file, bytes, stream | `v.CheckFile(path)`, `v.Check(name, data)`, `v.CheckReader(name, reader)` |
| Explicit URL or parsed Helium tree | `validator.ReadURL(u)` or `validator.ReadDocument(name, doc)`, then `v.CheckInput(input)` |
| Ordered validation of several inputs | `v.CheckBatch(inputs)` |
| Precomputed digest | Set `Input.Algorithm` and `Input.Digest` or use `input.WithDigest("SHA-512", sha512.New())` |
| Programmatic configuration | `validator.Config{Definition: &definition, Repository: directory}` with a `validator.Configuration` |
| Bundled rules in an embed.FS or ZIP | `validator.Load(validator.FromFS(fsys, "scenarios.xml"))` |
| XML report, report input, parsed report, extracted HTML | `result.Report`, `result.ReportInput`, `result.Document`, `result.HTML()` |
| Final report bytes and recommendation only | `report, recommendation := v.CheckReport(input)` |
| XPath on the report | `result.Matches(expression, namespaces)` |

Use `result.IsAcceptable()` for the scenario's recommendation. An acceptance
expression can accept a failed assertion or reject a valid document.
`IsWellformed()`, `IsSchemaValid()` and `IsSchematronValid()` expose the
individual checks. In 1.6 a skipped Schematron step with no failed assertions
can return true. `SchemaErrors`, `SchematronResults`, `FailedAsserts()` and
`CustomFailedAsserts()` expose details. A rejected or malformed document can
still have a report. Inspect `ProcessingErrors` separately from input I/O errors.

Byte and stream inputs default to SHA-256 over the original bytes. Parsed trees
use the name-based identifier from the Java tree adapter. Setting
`Input.OmitReportInput` avoids a second serialization when you only need the
final report. The CLI and daemon do this automatically unless intermediate
output is requested.

The HTTP service uses `CheckReport`. The caller owns the returned bytes and
can retain them across requests. A processing failure returns
`validator.Undefined` and an error report when available. Use `CheckInput`
to inspect the individual findings, processing errors or the full report tree.

## HTTP service

```sh
./validator -s src/test/resources/examples/simple/scenarios-with-relative-paths.xml \
    -D -H localhost -P 8080 -T 4
```

Send a single XML document per request. The last path component names the input.

```sh
curl -i -H 'Content-Type: application/xml' \
    --data-binary @src/test/resources/examples/simple/input/simple.xml \
    http://localhost:8080/simple.xml
```

Validation returns 200 for acceptance, 406 for rejection, and 422 for a
processing failure with a report. See the [HTTP interface](daemon.md#access-the-http-interface).
The health and configuration routes are `/server/health` and `/server/config`.
The configuration route rereads the first scenario file. Reloading compiled
rules requires a restart. Use `-G` to disable the UI. To provide your own HTTP
server and middleware, mount `daemon.NewHandler(v, daemon.Options{Threads: 4})`
from the module's `daemon` package.

## XRechnung execution

The loader recognizes the four EN 16931 and XRechnung UBL and CII rule
stylesheets shipped with the XRechnung 3.0.2 configuration dated 2026-09-02.
For these exact files, it compiles the Schematron patterns, priorities,
variables and XPath tests once. Both rule sets share a per-invoice index of
element names, attribute names and document order. Common path, comparison
and code-list tests run directly against the invoice tree. Expressions
outside this subset and ambiguous scalar arguments use the XPath engine.
Large sets of independent assertions run
on up to four workers per stylesheet, bounded by the Go scheduler's processor
count. Findings are collected in stylesheet order. Every request parses and
validates its own input. No completed report or decision is reused.

For the matching local report stylesheets, the validator builds the XHTML
document table in a single traversal. It keeps the original severity and
the scenario's override separate. With the stock acceptance expression,
`CheckReport` writes the table rows straight into the response buffer.
It evaluates acceptance on the report tree, then releases the temporary
documents. Custom acceptance expressions receive the complete tree,
including every table row.

SHA-256 checks cover the contents of the supported stylesheets and the
imported default report. New or modified templates use the general XSLT
engine. The original transforms are also available if specialized execution
fails. Restart the service to pick up configuration changes. Neither the CLI
nor the service requires a flag to use these optimizations.

See the [Java comparison](../benchmarks/results/README.md) and the
[16-client measurements](../benchmarks/concurrency/README.md) for the
tested versions, workload and verification commands.

## Resource access

Use trusted configurations. The default `StrictRelative` mode restricts local
resources and imports to the repository, including symlink traversal. The
Go API also provides `StrictLocal` and `AllowRemote`. A custom `Config.Resolve`
callback receives absolute URLs and controls access itself. Restrict its file
and network access and make it safe for concurrent calls. Input documents
cannot choose additional schemas through schema location hints. Document
type declarations in instances and secondary stylesheet output files are
disabled.

The service buffers input XML in memory and has no built-in authentication.
For public deployment, set body limits, timeouts, authentication and TLS in
your server or reverse proxy. Restrict access to the configuration endpoint.

## Verification

Run `make test` for vet and the unit tests, `make race` for the race detector
and `make bench` for the embedded benchmarks. The race detector requires a
supported platform and a C compiler. See the [comparison instructions](../benchmarks/README.md)
for cross-implementation tests, measured results and compatibility limits.
