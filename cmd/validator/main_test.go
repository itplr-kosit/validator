package main

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const (
	simple    = "../../src/test/resources/examples/simple/"
	scenarios = simple + "scenarios-with-relative-paths.xml"
	valid     = simple + "input/simple.xml"
)

func invoke(t *testing.T, status int, stdin io.Reader, args ...string) (string, string) {
	t.Helper()
	var out, diagnostics bytes.Buffer
	got := run(args, stdin, &out, &diagnostics)
	if got != status {
		t.Fatalf("run(%q) = %d, want %d\n%s\n%s", args, got, status, out.String(), diagnostics.String())
	}
	return out.String(), diagnostics.String()
}

func TestUsageAndErrors(t *testing.T) {
	for _, flag := range []string{"-?", "--help"} {
		stdout, stderr := invoke(t, 0, nil, flag)
		if strings.Count(stdout, "Usage:") != 1 || stderr != "" {
			t.Errorf("unexpected help output %q, %q", stdout, stderr)
		}
	}
	for _, tc := range []struct {
		args       []string
		status     int
		diagnostic string
	}{
		{nil, 0, "Missing required option: '--scenarios"},
		{[]string{"-s", "-r", simple}, 0, "Expected parameter for option"},
		{[]string{"-s", scenarios, "-p"}, 0, "Missing required argument(s): <files>"},
		{[]string{"-s", scenarios, "-l", "debug"}, 0, "Invalid value for option '--log-level'"},
		{[]string{"-s", scenarios, "-P", "invalid"}, 0, "is not an int"},
		{[]string{"-s", scenarios}, -2, "No test target found"},
		{[]string{"-s", "not-a-file", valid}, -2, "Not a valid path for scenario"},
		{[]string{"-s", scenarios, "-r", "not-a-directory", valid}, -2, "Not a valid path for repository"},
		{[]string{"-s", "named=" + scenarios, valid}, -2, "No repository location for scenario definition 'named'"},
		{[]string{"-s", "a=" + scenarios, "-s", "a=" + scenarios, valid}, -2, "Duplicate key a"},
		{[]string{"-s", scenarios, "missing-file"}, -2, "No test targets found"},
	} {
		stdout, stderr := invoke(t, tc.status, nil, tc.args...)
		if !strings.Contains(stderr, tc.diagnostic) || strings.Count(stdout+stderr, "Usage:") != 1 {
			t.Errorf("%q: missing %q in %s", tc.args, tc.diagnostic, stderr)
		}
	}
}

func TestDaemonOptions(t *testing.T) {
	o, err := parse([]string{"-DG", "-s", scenarios, "-H", "::1", "-P", "8123", "--threads", "4", "-X"})
	if err != nil || !o.serve || o.batch || !o.daemon.DisableGUI || o.daemon.Host != "::1" ||
		o.daemon.Port != 8123 || o.daemon.Threads != 4 || o.logLevel != "DEBUG" {
		t.Fatalf("daemon options = %+v (%v)", o, err)
	}
}

func TestMultiConfiguration(t *testing.T) {
	repo := simple + "repository"
	for _, tc := range []struct {
		args          []string
		first, second string
	}{
		{[]string{"-s", scenarios, "-s", simple + "otherScenarios.xml", "-r", simple, "-r", repo}, repo, simple},
		{[]string{"-s", "s1=" + scenarios, "-s", "s2=" + simple + "otherScenarios.xml", "-r", "s2=" + repo, "-r", "s1=" + simple}, simple, repo},
		{[]string{"-s", "s1=" + scenarios, "-s", "s2=" + simple + "otherScenarios.xml", "-r", repo}, repo, repo},
	} {
		opts, err := parse(tc.args)
		if err != nil {
			t.Fatal(err)
		}
		c := command{options: opts, stderr: io.Discard}
		configs, err := c.configs()
		first, _ := filepath.Abs(tc.first)
		second, _ := filepath.Abs(tc.second)
		if err != nil || len(configs) != 2 || configs[0].Repository != first || configs[1].Repository != second {
			t.Errorf("unexpected pairing for %q: %+v (%v)", tc.args, configs, err)
		}
	}
}

func TestBatch(t *testing.T) {
	output := filepath.Join(t.TempDir(), "output")
	out, diagnostics := invoke(t, 6, nil, "-s", scenarios, "-o", output, simple+"input")
	for _, text := range []string{"Processing of 9 objects completed", "Acceptable:  3  Rejected:  6  Processing errors:  1", "Validation failed!"} {
		if !strings.Contains(out, text) {
			t.Fatalf("expected %q\n%s\n%s", text, out, diagnostics)
		}
	}
	entries, err := os.ReadDir(output)
	if err != nil || len(entries) != 9 {
		t.Fatalf("reports: %v, %v", entries, err)
	}
}

func TestReportActions(t *testing.T) {
	output := t.TempDir()
	out, log := invoke(t, 0, nil, "-s", "s1="+simple+"scenarios.xml", "-r", "s1="+simple+"repository",
		"-r", "unused=.", "--report-prefix", "prefix", "--report-postfix", "postfix", "-o", output,
		valid, "--extract-html", "--serialize-report-input", "-pm", "--log-level", "INFO")
	for _, text := range []string{"Warning: repository definition \"unused\" is not used", "total memory", "Processing 1 object(s) completed"} {
		if !strings.Contains(log, text) {
			t.Errorf("missing %q in %s", text, log)
		}
	}
	for file, text := range map[string]string{
		"prefix-simple-postfix.xml": "test-report",
		"simple-null.html":          "some data",
		"simple-reportInput.xml":    "createReportInput",
	} {
		data, err := os.ReadFile(filepath.Join(output, file))
		if err != nil || !bytes.Contains(data, []byte(text)) {
			t.Errorf("%s: expected %q, got %q (%v)", file, text, data, err)
		}
		if strings.HasPrefix(file, "prefix-") && !strings.Contains(out, string(data)) {
			t.Error("printed report does not match the saved file")
		}
	}
}

func TestStdin(t *testing.T) {
	location, err := filepath.Abs(scenarios)
	if err != nil {
		t.Fatal(err)
	}
	source, err := os.ReadFile(valid)
	if err != nil {
		t.Fatal(err)
	}
	t.Chdir(t.TempDir())
	out, _ := invoke(t, 0, bytes.NewReader(source), "-s", location)
	if !strings.Contains(out, "|stdin        |   Y   |    Y     |ACCEPTABLE|") {
		t.Fatalf("missing stdin result in\n%s", out)
	}
	if _, err := os.Stat("stdin-report.xml"); err != nil {
		t.Fatal(err)
	}
}

func TestAssertionsDetermineStatus(t *testing.T) {
	output := t.TempDir()
	checks := filepath.Join(output, "checks.xml")
	data := `<assertions xmlns="http://www.xoev.de/de/validator/framework/1/assertions">
		<namespace prefix="r">http://validator.kosit.de/test-report</namespace>
		<assertion report-doc="simple.xml" test="count(/r:report) = 0">must fail</assertion>
		<assertion report-doc="simple-schema-invalid.xml" test="count(/r:report) = 1">report exists</assertion>
		<assertion report-doc="simple-schema-invalid.xml" test="/r:report/r:input">input exists</assertion>
	</assertions>`
	if err := os.WriteFile(checks, []byte(data), 0644); err != nil {
		t.Fatal(err)
	}
	out, log := invoke(t, 1, nil, "-l", "ERROR", "-s", scenarios, "-o", output, "-c", checks, valid)
	if !strings.Contains(out, "Assertions run: 1, Assertions failed:  1") || !strings.Contains(log, "Assertion mismatch: must fail") {
		t.Fatalf("%s\n%s", out, log)
	}
	out, _ = invoke(t, 0, nil, "-s", scenarios, "-o", output, "-c", checks, simple+"input/simple-schema-invalid.xml")
	if !strings.Contains(out, "Assertions run: 2, Assertions failed: 0") || !strings.Contains(out, "Rejected:  1") {
		t.Fatal(out)
	}
}

func TestOutputNames(t *testing.T) {
	for _, tc := range []struct{ name, prefix, postfix, want string }{
		{"one.two.xml", "", "", "one.two-report.xml"},
		{"one.two", "test", "", "test-one.two.xml"},
		{"one.XML", "test", "result", "test-one-result.xml"},
		{"one.two", "", "out", "one.two-out.xml"},
	} {
		c := command{options: options{prefix: tc.prefix, postfix: tc.postfix}}
		if got := c.reportName(tc.name); got != tc.want {
			t.Errorf("name = %q, want %q", got, tc.want)
		}
	}
}

func TestAssertionErrors(t *testing.T) {
	for _, tc := range []struct {
		expr       string
		status     int
		diagnostic string
	}{
		{")(", -2, "Can not compile xpath match expression"},
		{"error()", 1, "Error evaluating assertion"},
		{"", -2, "checks.xml"},
	} {
		dir := t.TempDir()
		path := filepath.Join(dir, "checks.xml")
		if tc.expr != "" {
			data := `<assertions xmlns="http://www.xoev.de/de/validator/framework/1/assertions">
			<assertion report-doc="simple.xml" test="` + tc.expr + `">test</assertion></assertions>`
			if err := os.WriteFile(path, []byte(data), 0644); err != nil {
				t.Fatal(err)
			}
		}
		_, log := invoke(t, tc.status, nil, "-l", "ERROR", "-s", scenarios, "-o", dir, "-c", path, valid)
		if !strings.Contains(log, tc.diagnostic) {
			t.Errorf("missing %q in %s", tc.diagnostic, log)
		}
		if _, err := os.Stat(filepath.Join(dir, "simple-report.xml")); err != nil {
			t.Fatal(err)
		}
	}
}
