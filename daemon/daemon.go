// Package daemon exposes the validator as an HTTP service.
package daemon

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path"
	"runtime"
	"runtime/metrics"
	"strconv"
	"strings"
	"sync/atomic"
	"syscall"
	"time"
	"unicode/utf8"

	"github.com/itplr-kosit/validator"
	"github.com/itplr-kosit/validator/src/main/resources"
)

// Options configures the service. Zero values select localhost, port 8080,
// one worker per available processor and the built-in user interface.
type Options struct {
	Host       string
	Port       int
	Threads    int
	DisableGUI bool
}

// ListenAndServe starts the standalone daemon and drains active requests on
// interrupt or SIGTERM. Applications managing their own listener, timeouts or
// shutdown can mount NewHandler on an http.Server.
func ListenAndServe(v *validator.Validator, opts Options) error {
	if strings.TrimSpace(opts.Host) == "" {
		opts.Host = "localhost"
	}
	if opts.Port <= 0 {
		opts.Port = 8080
	}
	address := net.JoinHostPort(opts.Host, strconv.Itoa(opts.Port))
	ln, err := net.Listen("tcp", address)
	if err != nil {
		return err
	}
	server := http.Server{
		Handler:           NewHandler(v, opts),
		ReadHeaderTimeout: 10 * time.Second,
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	serveErr := make(chan error, 1)
	go func() { serveErr <- server.Serve(ln) }()
	fmt.Println("Daemon started. Visit http://" + address)
	select {
	case err := <-serveErr:
		return err
	case <-ctx.Done():
		stop()
		fmt.Println("Shutting down daemon ...")
		timeout, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		if err := server.Shutdown(timeout); err != nil {
			server.Close()
			return err
		}
		return nil
	}
}

type handler struct {
	validator *validator.Validator
	gui       bool
	workers   chan struct{}
	counter   atomic.Uint64
}

// NewHandler returns a concurrent handler for validation, diagnostics and the GUI.
func NewHandler(v *validator.Validator, opts Options) http.Handler {
	if opts.Threads <= 0 {
		opts.Threads = runtime.GOMAXPROCS(0)
	}
	return &handler{
		validator: v,
		gui:       !opts.DisableGUI,
		workers:   make(chan struct{}, opts.Threads),
	}
}

func (h *handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	// Acquire a worker before buffering a request body. Cancelled requests
	// must not tie up a worker when their turn arrives.
	select {
	case h.workers <- struct{}{}:
		defer func() { <-h.workers }()
	case <-r.Context().Done():
		return
	}

	// The JDK HTTP server selects contexts by longest path prefix.
	switch {
	case strings.HasPrefix(r.URL.Path, "/server/health"):
		h.health(w)
	case strings.HasPrefix(r.URL.Path, "/server/config"):
		source := h.validator.ConfigurationXML()
		if len(source) == 0 {
			writeError(w, http.StatusNotFound, "No configuration found")
			return
		}
		writeXML(w, http.StatusOK, source)
	case r.Method == http.MethodPost:
		h.check(w, r)
	case !h.gui:
		writeError(w, http.StatusMethodNotAllowed, "Method not supported")
	case r.Method == http.MethodGet:
		serveGUI(w, r.URL.RequestURI())
	default:
		writeError(w, http.StatusMethodNotAllowed, "Method "+r.Method+" not supported")
	}
}

func writeError(w http.ResponseWriter, status int, message string) {
	w.Header().Set("Content-Type", "text/plain")
	w.WriteHeader(status)
	io.WriteString(w, message)
}

func writeXML(w http.ResponseWriter, status int, content []byte) {
	w.Header().Set("Content-Type", "application/xml")
	w.WriteHeader(status)
	w.Write(content)
}

func (h *handler) check(w http.ResponseWriter, r *http.Request) {
	// The 1.6 daemon treats a missing header differently from an empty one.
	if len(r.Header.Values("Content-Type")) == 0 {
		writeError(w, http.StatusInternalServerError, `Internal error: Cannot invoke "String.startsWith(String)" because the return value of "com.sun.net.httpserver.Headers.getFirst(String)" is null`)
		return
	}
	if strings.HasPrefix(r.Header.Get("Content-Type"), "multipart") {
		writeError(w, http.StatusBadRequest, "No content supplied")
		return
	}
	data, err := io.ReadAll(r.Body)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "Internal error: "+err.Error())
		return
	}
	if len(data) == 0 {
		writeError(w, http.StatusBadRequest, "No content supplied")
		return
	}

	name := r.URL.Path[strings.LastIndexByte(r.URL.Path, '/')+1:]
	if r.URL.Path == "/" {
		name = "supplied_instance_" + strconv.FormatUint(h.counter.Add(1), 10)
	} else if strings.TrimSpace(name) == "" {
		name = "StreamSource"
	}
	report, recommendation := h.validator.CheckReport(validator.Input{Name: name, Data: data, SinglePass: true})
	if report == nil {
		writeError(w, http.StatusInternalServerError, "Internal error: Can not serialize result")
		return
	}
	status := http.StatusOK
	if recommendation == validator.Undefined {
		status = http.StatusUnprocessableEntity
	} else if recommendation != validator.Acceptable {
		status = http.StatusNotAcceptable
	}
	writeXML(w, status, report)
}

func (h *handler) health(w http.ResponseWriter) {
	status := "DOWN"
	if h.validator.ScenarioCount() > 0 {
		status = "UP"
	}
	samples := []metrics.Sample{
		{Name: "/memory/classes/heap/objects:bytes"},
		{Name: "/memory/classes/heap/free:bytes"},
		{Name: "/memory/classes/heap/unused:bytes"},
		{Name: "/gc/gomemlimit:bytes"},
	}
	metrics.Read(samples)
	free := samples[1].Value.Uint64() + samples[2].Value.Uint64()
	total := free + samples[0].Value.Uint64()
	limit := samples[3].Value.Uint64()

	// Preserve the wire format used by the 1.6 daemon's JAXB marshaller.
	w.Header().Set("Content-Type", "application/xml")
	fmt.Fprintf(w, `<healthtype xmlns:ns2="http://www.xoev.de/de/validator/framework/1/daemon">`+
		`<ns2:status>%s</ns2:status><ns2:application><ns2:name>%s</ns2:name>`+
		`<ns2:version>%s</ns2:version><ns2:build>%s</ns2:build></ns2:application>`+
		`<ns2:memory><ns2:freeMemory>%d</ns2:freeMemory><ns2:maxMemory>%d</ns2:maxMemory>`+
		`<ns2:totalMemory>%d</ns2:totalMemory></ns2:memory></healthtype>`,
		status, validator.EngineName, validator.Version, validator.Build, free, limit, total)
}

var mediaTypes = map[string]string{
	".js":   "application/javascript",
	".css":  "text/css",
	".svg":  "image/svg+xml",
	".html": "text/html",
	".png":  "image/png",
}

func serveGUI(w http.ResponseWriter, uri string) {
	if uri == "/" {
		uri = "/index.html"
	}
	// embed.FS rejects traversal and only exposes packaged UI assets.
	file, err := resources.UI.Open("ui" + strings.TrimSuffix(uri, "/"))
	if err != nil {
		writeError(w, http.StatusNotFound, "not found")
		return
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil || !info.IsDir() && strings.HasSuffix(uri, "/") {
		writeError(w, http.StatusNotFound, "not found")
		return
	}
	contentType := mediaTypes[strings.ToLower(path.Ext(uri))]
	if contentType == "" {
		contentType = "text/markdown"
	}
	w.Header().Set("Content-Type", contentType)
	if info.IsDir() {
		return
	}
	if contentType == "image/png" {
		// The original GUI reads even binary resources through a UTF-8 Reader.
		// This deliberately preserves its wire bytes for existing clients.
		data, err := io.ReadAll(file)
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		w.Write(javaUTF8(data))
		return
	}
	io.Copy(w, file)
}

// javaUTF8 emits one replacement character per malformed sequence prefix,
// including UTF-16 surrogate encodings. Go normally replaces each bad byte.
func javaUTF8(data []byte) []byte {
	var out bytes.Buffer
	for len(data) > 0 {
		r, n := utf8.DecodeRune(data)
		out.WriteRune(r)
		if r == utf8.RuneError && n == 1 && len(data) > 1 {
			a, b := data[0], data[1]
			switch {
			case a < 0xe0 || a > 0xf4, a == 0xe0 && b < 0xa0, a == 0xf0 && b < 0x90, a == 0xf4 && b >= 0x90:
				// The first byte cannot be extended into a valid sequence.
			default:
				width := 3
				if a >= 0xf0 {
					width = 4
				}
				for n < len(data) && n < width && !utf8.RuneStart(data[n]) {
					n++
				}
			}
		}
		data = data[n:]
	}
	return out.Bytes()
}
