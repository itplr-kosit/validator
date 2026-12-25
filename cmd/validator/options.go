package main

import (
	"cmp"
	_ "embed"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"unicode/utf16"

	"github.com/itplr-kosit/validator"
	"github.com/itplr-kosit/validator/daemon"
)

//go:embed usage.txt
var usage string

type options struct {
	help, debug, serve, batch                 bool
	daemon                                    daemon.Options
	logLevel                                  string
	scenarios, repositories                   []definition
	outputDir, prefix, postfix, assertions    string
	html, serializeInput, printReport, memory bool
	files                                     []string
}

// Picocli accepts interleaved positional arguments and clusters of short
// options. The separator for long options in this CLI is a space.
var aliases = map[string]string{
	"-?": "--help", "-d": "--debug", "-X": "--debug-logging",
	"-l": "--log-level", "-r": "--repository", "-s": "--scenarios",
	"-D": "--daemon", "-G": "--disable-gui", "-H": "--host",
	"-P": "--port", "-T": "--threads", "-o": "--output-directory",
	"-h": "--html", "--extract-html": "--html", "-p": "--print",
	"-m": "--memory-stats", "-c": "--check-assertions",
}

var parameters = map[string]string{
	"--log-level": "<logLevel>", "--repository": "repository-path",
	"--scenarios": "scenario.xml", "--host": "<host>", "--port": "<port>",
	"--threads": "<workerCount>", "--output-directory": "<outputPath>",
	"--check-assertions": "assertions-file", "--report-prefix": "<reportPrefix>",
	"--report-postfix": "<reportPostfix>",
}

func parse(args []string) (options, error) {
	o := options{daemon: daemon.Options{Host: "localhost", Port: 8080, Threads: -1}, outputDir: ".", logLevel: "OFF"}
	seen := map[string]bool{}
	var unknown string
	for len(args) > 0 {
		arg := args[0]
		args = args[1:]
		if arg == "--" {
			o.files = append(o.files, args...)
			break
		}
		if arg == "-" || !strings.HasPrefix(arg, "-") {
			o.files = append(o.files, arg)
			continue
		}
		if len(arg) > 2 && arg[1] != '-' && aliases[arg[:2]] != "" {
			rest := arg[2:]
			arg = arg[:2]
			if parameters[aliases[arg]] == "" {
				rest = "-" + rest
			}
			args = append([]string{rest}, args...)
		}
		if name, ok := aliases[arg]; ok {
			arg = name
		}
		if seen[arg] && arg != "--scenarios" && arg != "--repository" {
			return o, fmt.Errorf("Option '%s' should be specified only once", arg)
		}
		seen[arg] = true
		var value string
		if label := parameters[arg]; label != "" {
			if len(args) == 0 {
				return o, fmt.Errorf("Missing required parameter for option '%s' (%s)", arg, label)
			}
			value, args = args[0], args[1:]
			if aliases[value] != "" || strings.HasPrefix(value, "--") {
				return o, fmt.Errorf("Expected parameter for option '%s' but found '%s'", arg, value)
			}
		}
		switch arg {
		case "--help":
			o.help = true
		case "--debug":
			o.debug = true
		case "--debug-logging":
			// Overrides --log-level regardless of option order.
		case "--log-level":
			if _, ok := levels[value]; !ok {
				return o, fmt.Errorf("Invalid value for option '--log-level': expected one of [INFO, WARN, DEBUG, TRACE, ERROR, OFF] (case-sensitive) but was '%s'", value)
			}
			o.logLevel = value
		case "--scenarios", "--repository":
			defs := &o.scenarios
			if arg == "--repository" {
				defs = &o.repositories
			}
			d, err := parseDefinition(*defs, value)
			if err != nil {
				return o, err
			}
			*defs = append(*defs, d)
		case "--daemon":
			o.serve = true
		case "--disable-gui":
			o.daemon.DisableGUI = true
		case "--host":
			o.daemon.Host = value
		case "--port", "--threads":
			num, err := strconv.ParseInt(value, 10, 32)
			if err != nil {
				return o, fmt.Errorf("Invalid value for option '%s': '%s' is not an int", arg, value)
			}
			if arg == "--port" {
				o.daemon.Port = int(num)
			} else {
				o.daemon.Threads = int(num)
			}
		case "--output-directory":
			o.outputDir = value
		case "--check-assertions":
			o.assertions = value
		case "--report-prefix":
			o.prefix = value
		case "--report-postfix":
			o.postfix = value
		case "--html":
			o.html = true
		case "--print":
			o.printReport = true
		case "--memory-stats":
			o.memory = true
		case "--serialize-report-input":
			o.serializeInput = true
		default:
			unknown = arg
		}
	}
	if seen["--debug-logging"] {
		o.logLevel = "DEBUG"
	}
	o.serve = o.serve || o.daemon.DisableGUI || seen["--host"] || seen["--port"] || seen["--threads"]
	o.batch = len(o.files) > 0 || o.html || o.printReport || o.serializeInput || o.memory ||
		seen["--output-directory"] || seen["--check-assertions"] || seen["--report-prefix"] || seen["--report-postfix"]
	switch {
	case o.help:
		return o, nil
	case len(o.scenarios) == 0:
		return o, errors.New("Missing required option: '--scenarios scenario.xml'")
	case unknown != "":
		return o, fmt.Errorf("Unknown option: '%s'", unknown)
	case o.batch && len(o.files) == 0:
		return o, errors.New("Error: Missing required argument(s): <files>")
	}
	return o, nil
}

type definition struct {
	name, path string
	unnamed    bool
}

func parseDefinition(previous []definition, value string) (definition, error) {
	name, path, named := strings.Cut(strings.TrimRight(value, "="), "=")
	if !named {
		index := 1
		for _, d := range previous {
			if d.unnamed {
				index++
			}
		}
		path, name = name, "default_"+strconv.Itoa(index)
	} else if strings.Contains(path, "=") {
		return definition{}, fmt.Errorf("Not a valid repository specification %s", value)
	}
	return definition{strings.TrimSpace(name), strings.TrimSpace(path), !named}, nil
}

func indexDefinitions(defs []definition) (map[string]string, error) {
	byName := make(map[string]string, len(defs))
	for _, d := range defs {
		if previous, ok := byName[d.name]; ok {
			return nil, fmt.Errorf("Duplicate key %s (attempted merging values %s and %s)", d.name, previous, d.path)
		}
		byName[d.name] = d.path
	}
	return byName, nil
}

// The reference CLI iterates Java HashMaps when choosing the fallback
// configuration and the first matching assertion group. Reproduce its bucket
// order, preserving insertion order among keys in the same bucket.
func mapOrder(names []string) {
	if len(names) < 2 {
		return
	}
	buckets := uint32(16)
	for int(buckets)*3/4 < len(names) {
		buckets *= 2
	}
	index := make(map[string]uint32, len(names))
	for _, name := range names {
		var hash uint32
		for _, ch := range utf16.Encode([]rune(name)) {
			hash = 31*hash + uint32(ch)
		}
		index[name] = (hash ^ (hash >> 16)) & (buckets - 1)
	}
	slices.SortStableFunc(names, func(a, b string) int { return cmp.Compare(index[a], index[b]) })
}

func (c *command) configs() ([]validator.Config, error) {
	scenarios, err := indexDefinitions(c.scenarios)
	if err != nil {
		return nil, err
	}
	repos, err := indexDefinitions(c.repositories)
	if err != nil {
		return nil, err
	}
	for _, repo := range c.repositories {
		if _, ok := scenarios[repo.name]; !ok && repo.name != "default_1" {
			fmt.Fprintf(c.stderr, "Warning: repository definition \"%s\" is not used\n", repo.name)
		}
	}
	configs := make([]validator.Config, 0, len(c.scenarios))
	names := make([]string, len(c.scenarios))
	for i, d := range c.scenarios {
		names[i] = d.name
	}
	mapOrder(names)
	for _, name := range names {
		path, err := filepath.Abs(scenarios[name])
		if err != nil {
			return nil, err
		}
		if fi, err := os.Stat(path); err != nil || !fi.Mode().IsRegular() {
			return nil, fmt.Errorf("Not a valid path for scenario definition specified: '%s'", path)
		}
		repo, ok := repos[name]
		if !ok {
			repo, ok = repos["default_1"]
		}
		if !ok {
			if !strings.HasPrefix(name, "default") {
				return nil, fmt.Errorf("No repository location for scenario definition '%s' specified", name)
			}
			repo = filepath.Dir(path)
		}
		repo, err = filepath.Abs(repo)
		if err != nil {
			return nil, err
		}
		if fi, err := os.Stat(repo); err != nil || !fi.IsDir() {
			return nil, fmt.Errorf("Not a valid path for repository definition specified: '%s'", repo)
		}
		configs = append(configs, validator.Config{Scenarios: path, Repository: repo})
	}
	return configs, nil
}
