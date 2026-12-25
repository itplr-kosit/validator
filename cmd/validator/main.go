// Command validator validates XML files against KoSIT scenarios or serves
// the same validator over HTTP.
package main

import (
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"strings"
	"time"

	"github.com/itplr-kosit/validator"
	"github.com/itplr-kosit/validator/daemon"
)

func main() {
	os.Exit(run(os.Args[1:], os.Stdin, os.Stdout, os.Stderr))
}

type command struct {
	options
	stdout, stderr io.Writer
}

func run(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	opts, err := parse(args)
	if err != nil {
		fmt.Fprintln(stderr, err)
		fmt.Fprint(stderr, usage)
		// The Java CLI translates picocli's USAGE status into HELP_REQUEST.
		return 0
	}
	if opts.help {
		fmt.Fprint(stdout, usage)
		return 0
	}
	c := command{opts, stdout, stderr}
	fmt.Fprintln(stdout, validator.EngineName, "version", validator.Version)
	status, err := c.execute(stdin)
	if err != nil {
		fmt.Fprintln(stderr, err)
		if opts.debug {
			fmt.Fprint(stderr, string(debug.Stack()))
		}
		fmt.Fprint(stdout, usage)
		return -2
	}
	if !opts.serve {
		fmt.Fprintln(stdout, "\n##############################")
		if status == 0 {
			fmt.Fprintln(stdout, "#   Validation successful!   #")
		} else {
			fmt.Fprintln(stdout, "#     Validation failed!     #")
		}
		fmt.Fprintln(stdout, "##############################")
	}
	return status
}

var levels = map[string]int{"TRACE": 0, "DEBUG": 1, "INFO": 2, "WARN": 3, "ERROR": 4, "OFF": 5}

func (c *command) log(level, format string, args ...any) {
	if levels[level] >= levels[c.logLevel] {
		fmt.Fprintf(c.stderr, "%s [%s] %s\n", time.Now().Format(time.DateTime), level, fmt.Sprintf(format, args...))
	}
}

func (c *command) execute(stdin io.Reader) (int, error) {
	var pipe []byte
	if c.serve {
		if c.batch {
			fmt.Fprintln(c.stderr, "Mixed mode configuration detected. Use either daemon mode or cli mode commandline options. They are mutual exclusive. Will ignore cli mode options")
		}
	} else {
		if f, ok := stdin.(*os.File); ok {
			info, err := f.Stat()
			if err != nil || info.Mode()&os.ModeCharDevice != 0 || info.Mode()&(os.ModeNamedPipe|os.ModeSocket) != 0 && !pipeReady(f) {
				stdin = nil
			}
		}
		if stdin != nil {
			data, err := io.ReadAll(stdin)
			if err != nil {
				return 0, err
			}
			pipe = data
		}
		if !c.batch && len(pipe) == 0 {
			return 0, fmt.Errorf("No test target found")
		}
	}

	start := time.Now()
	configs, err := c.configs()
	if err != nil {
		return 0, err
	}
	v, err := validator.Load(configs...)
	if err != nil {
		return 0, err
	}
	for i, info := range v.Configurations() {
		config := configs[i]
		repo := strings.TrimSuffix(escapedPath(config.Repository), "/") + "/"
		fmt.Fprintf(c.stdout, "Loading scenarios from  file://%s\nUsing repository  file://%s\n\n", escapedPath(config.Scenarios), repo)
		author := info.Author
		if author == "" {
			author = "null"
		}
		fmt.Fprintf(c.stdout, "Loaded \"%s\" by %s from %s \nThe following scenarios are available:\n", info.Name, author, info.Date)
		c.log("INFO", "Loaded scenarios for %s by %s from %s.", info.Name, author, info.Date)
		for _, scenario := range info.Scenarios {
			fmt.Fprintln(c.stdout, "  *", scenario.Name)
		}
		fmt.Fprintln(c.stdout)
	}
	if c.serve {
		fmt.Fprintln(c.stdout, "\nStarting daemon mode ...")
		return 0, daemon.ListenAndServe(v, c.daemon)
	}

	if err := os.MkdirAll(c.outputDir, 0755); err != nil {
		return 0, fmt.Errorf("Invalid target directory %s specified: %w", c.outputDir, err)
	}
	assertions, err := loadAssertions(c.assertions)
	if err != nil {
		return 0, err
	}
	c.log("INFO", "Setup completed in %dms\n", time.Since(start).Milliseconds())
	inputs, err := c.inputs(pipe)
	if err != nil {
		return 0, err
	}
	return c.validate(v, inputs, assertions)
}

// Paths in the configuration listing are rendered as file URIs.
func escapedPath(path string) string {
	path = filepath.ToSlash(path)
	if !strings.HasPrefix(path, "/") {
		path = "/" + path
	}
	return (&url.URL{Path: path}).EscapedPath()
}

type input struct {
	path string
	data []byte
}

func (c *command) inputs(pipe []byte) ([]input, error) {
	var inputs []input
	for _, path := range c.files {
		abs, err := filepath.Abs(path)
		if err != nil {
			return nil, err
		}
		info, err := os.Stat(abs)
		if err != nil {
			c.log("WARN", "The specified test target %s does not exist. Will be ignored", path)
			continue
		}
		if !info.IsDir() {
			inputs = append(inputs, input{path: abs})
			continue
		}
		entries, err := os.ReadDir(abs)
		if err != nil {
			return nil, err
		}
		for _, entry := range entries {
			if !entry.IsDir() && strings.EqualFold(filepath.Ext(entry.Name()), ".xml") {
				inputs = append(inputs, input{path: filepath.Join(abs, entry.Name())})
			}
		}
	}
	if len(pipe) > 0 {
		inputs = append(inputs, input{data: pipe})
	}
	if len(inputs) == 0 {
		return nil, fmt.Errorf("No test targets found. Nothing to check. Will quit now!")
	}
	return inputs, nil
}

type outcome struct {
	result *validator.Result
	err    error
}

func (in input) check(v *validator.Validator, serializeInput bool) <-chan outcome {
	done := make(chan outcome, 1)
	go func() {
		if in.path == "" {
			done <- outcome{result: v.CheckInput(validator.Input{Name: "stdin", Data: in.data, SinglePass: true, OmitReportInput: !serializeInput})}
			return
		}
		file, err := validator.ReadFile(in.path)
		if err != nil {
			done <- outcome{err: err}
			return
		}
		file.OmitReportInput = !serializeInput
		done <- outcome{result: v.CheckInput(file)}
	}()
	return done
}

func (c *command) validate(v *validator.Validator, inputs []input, assertions *assertionSet) (int, error) {
	start := time.Now()
	tick := start
	fmt.Fprintf(c.stdout, "\nProcessing of %d objects started\n", len(inputs))

	dir, err := os.OpenRoot(c.outputDir)
	if err != nil {
		return 0, err
	}
	defer dir.Close()
	// A bounded window keeps at most one pending result per worker. Consume
	// in input order so printing and colliding output paths stay deterministic.
	window := make([]<-chan outcome, min(len(inputs), runtime.GOMAXPROCS(0)))
	c.log("DEBUG", "Checking %d inputs with %d workers", len(inputs), len(window))
	for i := range window {
		window[i] = inputs[i].check(v, c.serializeInput)
	}
	rows := make(map[string]row, len(inputs))
	for i := range inputs {
		slot := i % len(window)
		out := <-window[slot]
		if out.err != nil {
			return 0, out.err
		}
		if next := i + len(window); next < len(inputs) {
			window[slot] = inputs[next].check(v, c.serializeInput)
		}
		if err := c.writeResult(dir, out.result, assertions); err != nil {
			return 0, err
		}
		rows[out.result.Name] = summarize(out.result)
		if time.Since(tick) >= 6*time.Second {
			tick = time.Now()
			fmt.Fprintf(c.stdout, "%d/%d objects processed\n", len(rows), len(inputs))
		}
	}
	ms := time.Since(start).Milliseconds()
	fmt.Fprintf(c.stdout, "Processing of %d objects completed in %dms\n", len(inputs), ms)
	c.log("INFO", "Processing %d object(s) completed in %dms", len(inputs), ms)
	return printResults(c.stdout, rows, assertions), nil
}
