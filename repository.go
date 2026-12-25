package validator

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/itplr-kosit/validator/internal/schema"
	"github.com/lestrrat-go/helium"
	"github.com/lestrrat-go/helium/xpath3"
	"github.com/lestrrat-go/helium/xslt3"
)

// ResolvingMode controls which resources a configuration can read.
type ResolvingMode int

const (
	StrictRelative ResolvingMode = iota // files under the repository only
	StrictLocal                         // all local files
	AllowRemote                         // local files and HTTP(S)
)

type repository struct {
	base   *url.URL
	mode   ResolvingMode
	custom func(string) ([]byte, error)
}

func absoluteURL(location string) (*url.URL, error) {
	if location == "" {
		return nil, errors.New("empty location")
	}
	if !filepath.IsAbs(location) {
		if u, err := url.Parse(location); err == nil && u.IsAbs() {
			return u, nil
		}
	}
	abs, err := filepath.Abs(location)
	if err != nil {
		return nil, err
	}
	return fileURL(abs), nil
}

func fileURL(abs string) *url.URL {
	path := filepath.ToSlash(abs)
	if !strings.HasPrefix(path, "/") {
		path = "/" + path // Windows drive letter
	}
	return &url.URL{Scheme: "file", Path: path}
}

func localPath(u *url.URL) string {
	path := u.Path
	if runtime.GOOS == "windows" && len(path) >= 4 && path[0] == '/' && path[2:4] == ":/" {
		path = path[1:]
	}
	return filepath.FromSlash(path)
}

func newRepository(cfg Config, location *url.URL) (*repository, error) {
	if cfg.Mode < StrictRelative || cfg.Mode > AllowRemote {
		return nil, errors.New("invalid resolving mode")
	}
	var base *url.URL
	var err error
	switch {
	case cfg.Repository != "":
		base, err = absoluteURL(cfg.Repository)
	case location != nil:
		base = location.ResolveReference(&url.URL{Path: "."})
	default:
		base, err = absoluteURL(".")
	}
	if err != nil {
		return nil, err
	}
	if !strings.HasSuffix(base.Path, "/") {
		base.Path += "/"
		base.RawPath = ""
	}
	return &repository{base, cfg.Mode, cfg.Resolve}, nil
}

func (cfg Config) readURL(u *url.URL) ([]byte, error) {
	if cfg.Resolve != nil {
		return cfg.Resolve(u.String())
	}
	switch u.Scheme {
	case "file":
		if u.Host != "" || !filepath.IsAbs(localPath(u)) {
			return nil, fmt.Errorf("invalid file URI %q", u)
		}
		return os.ReadFile(localPath(u))
	case "http", "https":
		if cfg.Mode == AllowRemote {
			client := http.Client{Timeout: 30 * time.Second}
			resp, err := client.Get(u.String())
			if err != nil {
				return nil, err
			}
			defer resp.Body.Close()
			if resp.StatusCode != http.StatusOK {
				return nil, fmt.Errorf("reading %s: %s", u, resp.Status)
			}
			return io.ReadAll(resp.Body)
		}
	}
	return nil, fmt.Errorf("access to %s is disabled", u)
}

func (r *repository) read(uri string) ([]byte, error) {
	u, err := r.base.Parse(uri)
	if err != nil {
		return nil, err
	}
	if r.mode != StrictRelative || r.custom != nil {
		return (Config{Mode: r.mode, Resolve: r.custom}).readURL(u)
	}
	if u.Scheme != "file" || u.Host != "" || r.base.Scheme != "file" || r.base.Host != "" {
		return nil, fmt.Errorf("resource outside repository: %s", uri)
	}
	base := localPath(r.base)
	name, err := filepath.Rel(base, localPath(u))
	if err != nil || !filepath.IsLocal(name) {
		return nil, fmt.Errorf("resource outside repository: %s", uri)
	}
	// os.Root also checks symlinks, including those in intermediate directories.
	root, err := os.OpenRoot(base)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	return root.ReadFile(name)
}

func (r *repository) compileSchema(files []string) (*schema.Schema, error) {
	locations := make([]string, len(files))
	for i, f := range files {
		u, err := r.base.Parse(strings.TrimSpace(f))
		if err != nil {
			return nil, err
		}
		locations[i] = u.String()
	}
	return schema.CompileWithResolver(locations, r.read)
}

// Resolve handles stylesheet imports. ResolveURI is used at transformation
// time for document(), unparsed-text() and other external resource reads.
func (r *repository) Resolve(uri string) (io.ReadCloser, error) {
	data, err := r.read(uri)
	if err != nil {
		return nil, err
	}
	if bytes.Contains(data, []byte("<!DOCTYPE")) {
		if _, err = parse(data, uri); err != nil {
			return nil, err
		}
	}
	return io.NopCloser(bytes.NewReader(data)), nil
}

func (r *repository) ResolveURI(uri string) (io.ReadCloser, error) { return r.Resolve(uri) }

func (r *repository) HandleResultDocument(string, *helium.Document, *xslt3.OutputDef) error {
	return errors.New("secondary result documents are disabled")
}

// Expand a leading union followed by a path, e.g. (a|b)/c, into
// a/c|b/c. This is equivalent for node paths and lets Helium compile
// grouped match patterns emitted by SchXslt. Leave nested unions,
// quoted strings, and filters on the entire group alone.
var groupedPath = regexp.MustCompile(`^\(([^()'"]+\|[^()'"]+)\)(/[^|]*)$`)

func expandPattern(pattern string) string {
	m := groupedPath.FindStringSubmatch(pattern)
	if m == nil {
		return pattern
	}
	paths := strings.Split(m[1], "|")
	for i, path := range paths {
		if strings.Count(path, "[") != strings.Count(path, "]") {
			return pattern
		}
		paths[i] = strings.TrimSpace(path) + m[2]
	}
	return strings.Join(paths, " | ")
}

// Generated Schematron tests often wrap a child path in two not() calls.
// xsl:if already takes its effective boolean value. Preserve the original
// test attribute in the SVRL output, including its spelling.
const qnamePattern = `[a-zA-Z_][\w.-]*:[a-zA-Z_][\w.-]*`

var pathTest = regexp.MustCompile(`^not\(not\(((?:` + qnamePattern + `|\(` + qnamePattern + `\|` + qnamePattern + `\))(?:/` + qnamePattern + `)*)\)\)$`)

const xsltNS = "http://www.w3.org/1999/XSL/Transform"

// Imported modules have their own namespace scope. Helium also carries
// bindings from the importing stylesheet into literal result elements of
// the imported module. Scope those bindings to the declarations that use
// them instead. Leave complex headers with namespace-sensitive options alone.
func scopeImports(root *helium.Element) error {
	if root.URI() != xsltNS || (root.LocalName() != "stylesheet" && root.LocalName() != "transform") {
		return nil
	}
	var declarations []*helium.Element
	imports := false
	for e := range helium.ChildElements(root) {
		if e.URI() == xsltNS && (e.LocalName() == "include" || e.LocalName() == "import") {
			if _, ok := e.GetAttribute("use-when"); ok {
				return nil
			}
			imports = true
		} else {
			declarations = append(declarations, e)
		}
	}
	if !imports {
		return nil
	}
	for _, a := range root.Attributes() {
		if a.Name() != "version" && a.Name() != "exclude-result-prefixes" {
			return nil
		}
	}
	excluded, _ := root.GetAttribute("exclude-result-prefixes")
	if excluded == "#all" {
		return nil
	}
	for _, ns := range root.Namespaces() {
		prefix := ns.Prefix()
		if prefix == "" || ns.URI() == xsltNS || slices.Contains(strings.Fields(excluded), prefix) {
			continue
		}
		for _, e := range declarations {
			if !slices.ContainsFunc(e.Namespaces(), func(n *helium.Namespace) bool { return n.Prefix() == prefix }) {
				if err := e.DeclareNamespace(prefix, ns.URI()); err != nil {
					return err
				}
			}
		}
		root.RemoveNamespaceByPrefix(prefix)
	}
	return nil
}

// Keep the full compiler available when a specialized operation is
// unsupported or fails (including dynamic XPath evaluation errors).
type compiledStyle struct {
	sheet      *xslt3.Stylesheet
	sch        *schProgram
	fastReport *fastReport
}

func (r *repository) stylesheet(name string) (*xslt3.Stylesheet, error) {
	style, err := r.compileStyle(name)
	if err != nil {
		return nil, err
	}
	return style.sheet, nil
}

func (r *repository) compileStyle(name string) (*compiledStyle, error) {
	uri, err := r.base.Parse(strings.TrimSpace(name))
	if err != nil {
		return nil, err
	}
	data, err := r.read(uri.String())
	if err != nil {
		return nil, err
	}
	doc, err := parse(data, uri.String())
	if err != nil {
		return nil, err
	}
	style := new(compiledStyle)
	if supportedSchXslt(data) {
		style.sch, _ = compileSchProgram(doc.DocumentElement())
	} else if doc.DocumentElement().LocalName() == "stylesheet" && r.custom == nil {
		style.fastReport = compileFastReport(r, name, data)
	}
	if err := scopeImports(doc.DocumentElement()); err != nil {
		return nil, err
	}
	for node := range helium.Descendants(doc.DocumentElement()) {
		e, ok := node.(*helium.Element)
		if !ok || e.URI() != xsltNS {
			continue
		}
		switch e.LocalName() {
		case "if":
			test, _ := e.GetAttribute("test")
			if !strings.HasPrefix(test, "not(not(") {
				continue
			}
			if m := pathTest.FindStringSubmatch(test); m != nil {
				err = e.SetAttribute("test", m[1])
			}
		case "template":
			p, _ := e.GetAttribute("match")
			if expanded := expandPattern(p); expanded != p {
				err = e.SetAttribute("match", expanded)
			}
		}
		if err != nil {
			return nil, err
		}
	}
	style.sheet, err = xslt3.NewCompiler().BaseURI(uri.String()).URIResolver(style.fastReport.source(r)).Compile(context.Background(), doc)
	return style, err
}

// The XML instance cannot select additional schemas. Only the scenario's
// compiled schema set is authoritative. Mark hints as unresolved without
// removing the attributes from the input delivered to the stylesheet.
type instanceResolver struct {
	*repository
	hints map[string]bool
}

func (r instanceResolver) ResolveURI(uri string) (io.ReadCloser, error) {
	if r.hints[uri] {
		return nil, os.ErrNotExist
	}
	return r.repository.ResolveURI(uri)
}

func (r *repository) transform(ctx context.Context, ss *xslt3.Stylesheet, doc, input *helium.Document) (*helium.Document, error) {
	if ss == nil {
		return doc, nil
	}
	res := instanceResolver{repository: r}
	const xsi = "http://www.w3.org/2001/XMLSchema-instance"
	for _, a := range doc.DocumentElement().Attributes() {
		if a.URI() != xsi {
			continue
		}
		var hints []string
		switch a.LocalName() {
		case "schemaLocation":
			fields := strings.Fields(a.Value())
			for i := 1; i < len(fields); i += 2 {
				hints = append(hints, fields[i])
			}
		case "noNamespaceSchemaLocation":
			hints = []string{strings.TrimSpace(a.Value())}
		}
		for _, h := range hints {
			if res.hints == nil {
				res.hints = map[string]bool{}
			}
			res.hints[h] = true
			if base, err := url.Parse(doc.URL()); err == nil {
				if u, err := base.Parse(h); err == nil {
					res.hints[u.String()] = true
				}
			}
		}
	}
	inv := ss.Transform(doc).URIResolver(res).ResultDocumentHandler(r)
	if input != nil {
		inv = inv.SetParameter("input-document", xpath3.SingleNode(input))
	}
	return inv.Do(ctx)
}
