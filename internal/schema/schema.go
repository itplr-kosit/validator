// Package schema compiles XSD 1.0 schema sets and validates XML instances.
package schema

import (
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"strings"
	"sync"

	"github.com/jacoelho/xsd"
	"github.com/jacoelho/xsd/xsderrors"
)

// Schema is safe for concurrent validation. No resources are fetched after compilation.
type Schema struct {
	validate func([]byte) []Error
}

type Error struct {
	Message, Severity string
	Row, Column       int
}

// CompileFS reads the entire schema set from fsys, including nested imports.
func CompileFS(fsys fs.FS, files ...string) (*Schema, error) {
	names := make([]string, len(files))
	for i, file := range files {
		if !fs.ValidPath(file) {
			return nil, fmt.Errorf("invalid schema path %q", file)
		}
		names[i] = (&url.URL{Scheme: "embedded", Path: "/" + file}).String()
	}
	return CompileWithResolver(names, func(uri string) ([]byte, error) {
		u, err := url.Parse(uri)
		if err != nil || u.Scheme != "embedded" || u.Host != "" {
			return nil, fmt.Errorf("external schema URI %q", uri)
		}
		return fs.ReadFile(fsys, strings.TrimPrefix(u.Path, "/"))
	})
}

// CompileWithResolver resolves schema references against the referring URI
// (including xml:base) and uses read as the sole source of schema bytes.
func CompileWithResolver(files []string, read func(uri string) ([]byte, error)) (*Schema, error) {
	type cachedSource struct {
		source xsd.SchemaSource
		data   []byte
	}
	cache := make(map[string]cachedSource)
	var documents [][]byte
	load := func(uri string) (xsd.SchemaSource, error) {
		if cached, ok := cache[uri]; ok {
			return cached.source, nil
		}
		data, err := read(uri)
		if err != nil {
			return xsd.SchemaSource{}, err
		}
		data, err = asUTF8(data)
		if err == nil {
			data, err = withoutDTD(data)
		}
		if err != nil {
			return xsd.SchemaSource{}, fmt.Errorf("%s: %w", uri, err)
		}
		src := xsd.Bytes(uri, data)
		cache[uri] = cachedSource{src, data}
		documents = append(documents, data)
		return src, nil
	}
	resolve := func(base, location string) (xsd.SchemaSource, error) {
		u, err := url.Parse(base)
		if err != nil {
			return xsd.SchemaSource{}, err
		}
		ref, err := u.Parse(location)
		if err != nil {
			return xsd.SchemaSource{}, err
		}
		return load(ref.String())
	}
	sources := make([]xsd.SchemaSource, len(files))
	for i, uri := range files {
		src, err := load(uri)
		if err != nil {
			return nil, err
		}
		sources[i] = src.WithResolver(resolve)
	}
	engine, err := xsd.Compile(sources...)
	if err != nil {
		if d, ok := errors.AsType[*xsderrors.Error](err); ok && d.Code() == xsderrors.CodeUnsupportedRedefine {
			return compileRedefinition(files, func(uri string) ([]byte, error) {
				_, err := load(uri)
				return cache[uri].data, err
			})
		}
		return nil, err
	}
	index := sync.OnceValue(func() *declarations { return readDeclarations(documents) })
	return &Schema{validate: func(data []byte) []Error {
		return validateInstance(engine, data, index)
	}}, nil
}

// Some standard schema distributions (including UBL's XML Signature schema)
// contain a redundant internal DTD. Ignore the declaration, never expanding
// entities or opening an external subset. References to its entities still fail.
func withoutDTD(data []byte) ([]byte, error) {
	if !bytes.Contains(data, []byte("<!DOCTYPE")) {
		return data, nil
	}
	dec := xml.NewDecoder(bytes.NewReader(data))
	for {
		start := dec.InputOffset()
		token, err := dec.RawToken()
		if err != nil {
			return nil, err
		}
		switch t := token.(type) {
		case xml.StartElement:
			return data, nil
		case xml.Directive:
			if !bytes.HasPrefix(t, []byte("DOCTYPE ")) || bytes.Contains(t, []byte("SYSTEM")) || bytes.Contains(t, []byte("PUBLIC")) {
				return nil, errors.New("external DTDs are disabled")
			}
			return append(data[:start:start], data[dec.InputOffset():]...), nil
		}
	}
}

// Validate returns nil for a valid instance. The fast path is streaming and
// does not allocate another document tree or apply schema defaults to input.
func (s *Schema) Validate(data []byte) []Error {
	data, err := asUTF8(data)
	if err != nil {
		return []Error{{Message: err.Error(), Severity: "SEVERITY_ERROR"}}
	}
	return s.validate(data)
}

func validateInstance(engine *xsd.Engine, data []byte, index func() *declarations) []Error {
	// The input has already been read and parsed. Let the schema engine
	// handle embedded attachments larger than its 4 MiB default text limit.
	var opts xsd.ValidateOptions
	if n := int64(len(data)); n > 4<<20 {
		opts.MaxInstanceTextBytes = n
		opts.MaxInstanceTokenBytes = n
		opts.MaxInstanceBytes = n
	}
	if err := engine.ValidateWithOptions(bytes.NewReader(data), opts); err != nil {
		if retry := nonNillableContent(data, err); retry != nil {
			if contentErr := engine.ValidateWithOptions(bytes.NewReader(retry), opts); contentErr != nil {
				err = contentErr
			}
		}
		return diagnostics(data, err, index)
	}
	return nil
}
