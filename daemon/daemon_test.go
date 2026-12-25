package daemon

import (
	"bytes"
	"encoding/xml"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/itplr-kosit/validator"
)

const simple = "../src/test/resources/examples/simple/"

func loadValidator(t testing.TB) *validator.Validator {
	t.Helper()
	v, err := validator.Load(validator.Config{
		Scenarios:  simple + "scenarios.xml",
		Repository: simple + "repository",
	})
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func readFixture(t testing.TB, filename string) []byte {
	t.Helper()
	data, err := os.ReadFile(simple + filename)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func request(h http.Handler, method, uri, contentType string, data []byte) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, uri, bytes.NewReader(data))
	if contentType != "" {
		r.Header.Set("Content-Type", contentType)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

func TestValidation(t *testing.T) {
	h := NewHandler(loadValidator(t), Options{DisableGUI: true})
	for _, test := range []struct {
		file   string
		status int
	}{
		{"simple.xml", 200},
		{"foo.xml", 200},
		{"simple-schematron-invalid.xml", 200}, // acceptMatch overrides assertions
		{"foo-schematron-invalid.xml", 406},
		{"foo-custom-level-error.xml", 406},
		{"simple-schema-invalid.xml", 406},
		{"withManualReject.xml", 406},
		{"unknown.xml", 406},
		{"simple-not-wellformed.xml", 422},
		{"no-xml.file", 422},
	} {
		t.Run(test.file, func(t *testing.T) {
			t.Parallel()
			data := readFixture(t, "input/"+test.file)
			w := request(h, "POST", "/upload/a%20"+test.file+"?key=value", "application/xml", data)
			if w.Code != test.status || w.Header().Get("Content-Type") != "application/xml" {
				t.Fatalf("got %d %v %s", w.Code, w.Header(), w.Body)
			}
			var report struct {
				Ref    string `xml:"result>createReportInput>documentIdentification>documentReference"`
				Row    int    `xml:"result>createReportInput>validationResultsXmlSchema>xmlSyntaxError>rowNumber"`
				Column int    `xml:"result>createReportInput>validationResultsXmlSchema>xmlSyntaxError>columnNumber"`
			}
			if err := xml.Unmarshal(w.Body.Bytes(), &report); err != nil {
				t.Fatal(err)
			}
			if want := "a " + test.file; report.Ref != want {
				t.Errorf("document reference = %q, want %q", report.Ref, want)
			}
			if test.file == "simple-schema-invalid.xml" && (report.Row != 17 || report.Column != 18) {
				t.Errorf("streamed schema error at %d:%d, want 17:18", report.Row, report.Column)
			}
		})
	}
}

func TestChunkedAndUnnamedInputs(t *testing.T) {
	s := httptest.NewServer(NewHandler(loadValidator(t), Options{Threads: 1}))
	defer s.Close()
	for i := 1; i <= 2; i++ {
		body := io.NopCloser(strings.NewReader("<unknown/>"))
		resp, err := s.Client().Post(s.URL, "application/xml", body)
		if err != nil {
			t.Fatal(err)
		}
		report, err := io.ReadAll(resp.Body)
		resp.Body.Close()
		if err != nil {
			t.Fatal(err)
		}
		want := fmt.Sprintf(">supplied_instance_%d<", i)
		if resp.StatusCode != 406 || !bytes.Contains(report, []byte(want)) {
			t.Fatalf("unexpected response %d %s", resp.StatusCode, report)
		}
	}
}

func TestRouting(t *testing.T) {
	for _, tc := range []struct {
		method, path, contentType, data string
		disableGUI                      bool
		status                          int
		responseType, contains          string
	}{
		{"GET", "/", "", "", false, 200, "text/html", "KoSIT Validator Daemon"},
		{"GET", "/index.html", "", "", false, 200, "text/html", "KoSIT Validator Daemon"},
		{"GET", "/img/logo.svg", "", "", false, 200, "image/svg+xml", "<svg"},
		{"GET", "/img/docusaurus.png", "", "", false, 200, "image/png", "\uFFFDPNG"},
		{"GET", "/%69ndex.html", "", "", false, 404, "text/plain", "not found"},
		{"GET", "/index.html?query", "", "", false, 404, "text/plain", "not found"},
		{"GET", "/unknown.md", "", "", false, 404, "text/plain", "not found"},
		{"GET", "/../app-info.properties", "", "", false, 404, "text/plain", "not found"},
		{"GET", "/", "", "", true, 405, "text/plain", "Method not supported"},
		{"PUT", "/", "", "", false, 405, "text/plain", "Method PUT not supported"},
		{"POST", "/", "application/xml", "", false, 400, "text/plain", "No content supplied"},
		{"POST", "/", "multipart/form-data", "<x/>", true, 400, "text/plain", "No content supplied"},
		{"POST", "/", "", "<x/>", false, 500, "text/plain", "Internal error"},
	} {
		t.Run(tc.method+" "+tc.path, func(t *testing.T) {
			h := NewHandler(nil, Options{DisableGUI: tc.disableGUI})
			w := request(h, tc.method, tc.path, tc.contentType, []byte(tc.data))
			if w.Code != tc.status || w.Header().Get("Content-Type") != tc.responseType || !strings.Contains(w.Body.String(), tc.contains) {
				t.Errorf("unexpected response %d %v %.200s", w.Code, w.Header(), w.Body)
			}
		})
	}
}

func TestMonitoring(t *testing.T) {
	h := NewHandler(loadValidator(t), Options{DisableGUI: true})
	w := request(h, "GET", "/server/config?print", "", nil)
	if w.Code != 200 || w.Header().Get("Content-Type") != "application/xml" || !bytes.Equal(w.Body.Bytes(), readFixture(t, "scenarios.xml")) {
		t.Errorf("unexpected config %d %v %.200s", w.Code, w.Header(), w.Body)
	}
	w = request(h, "POST", "/server/health/", "", nil)
	if w.Code != 200 || w.Header().Get("Content-Type") != "application/xml" {
		t.Fatalf("unexpected health response %d %v", w.Code, w.Header())
	}
	var health struct {
		XMLName xml.Name `xml:"healthtype"`
		Status  string   `xml:"http://www.xoev.de/de/validator/framework/1/daemon status"`
		Name    string   `xml:"application>name"`
		Version string   `xml:"application>version"`
		Free    uint64   `xml:"memory>freeMemory"`
		Max     uint64   `xml:"memory>maxMemory"`
		Total   uint64   `xml:"memory>totalMemory"`
	}
	if err := xml.Unmarshal(w.Body.Bytes(), &health); err != nil {
		t.Fatal(err)
	}
	if health.Status != "UP" || health.Name != validator.EngineName || health.Version != validator.Version || health.Free > health.Total || health.Max == 0 || health.Total == 0 {
		t.Errorf("unexpected health information %+v", health)
	}
}

func TestMissingConfiguration(t *testing.T) {
	filename := t.TempDir() + "/scenarios.xml"
	if err := os.WriteFile(filename, readFixture(t, "scenarios.xml"), 0600); err != nil {
		t.Fatal(err)
	}
	v, err := validator.Load(validator.Config{Scenarios: filename, Repository: simple + "repository"})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filename); err != nil {
		t.Fatal(err)
	}
	w := request(NewHandler(v, Options{}), "GET", "/server/config", "", nil)
	if w.Code != 404 || w.Body.String() != "No configuration found" {
		t.Errorf("unexpected response %d %.200s", w.Code, w.Body)
	}
}
