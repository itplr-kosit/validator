package schema

import (
	"context"
	"encoding/xml"
	"errors"
	"io/fs"

	"github.com/lestrrat-go/helium"
	"github.com/lestrrat-go/helium/xsd"
)

// The streaming validator explicitly does not support xs:redefine. Compile
// these schema sets with Helium's XSD 1.0 processor, using the same resolver.
func compileRedefinition(files []string, read func(string) ([]byte, error)) (*Schema, error) {
	ctx := context.Background()
	parser := helium.NewParser().BlockXXE(true)
	base := files[0]
	source, err := read(files[0])
	if err != nil {
		return nil, err
	}
	if len(files) > 1 {
		base = "schema:///collection.xsd"
		source, err = collection(files, read)
		if err != nil {
			return nil, err
		}
	}
	root, err := parser.BaseURI(base).Parse(ctx, source)
	if err != nil {
		return nil, err
	}
	loader := &schemaFiles{read: read}
	model, err := xsd.NewCompiler().Version(xsd.Version10).Parser(parser).FS(loader).BaseDir(base).Compile(ctx, root)
	// Helium retains the filesystem for xsi:schemaLocation. Disable it
	// before publishing the schema, including for opt-in remote repositories.
	loader.read = nil
	if err != nil {
		return nil, err
	}
	return &Schema{validate: func(data []byte) []Error {
		doc, err := parser.Parse(ctx, data)
		if err != nil {
			return []Error{{Message: err.Error(), Severity: "SEVERITY_ERROR"}}
		}
		if doc.IntSubset() != nil || doc.ExtSubset() != nil {
			return []Error{{Message: "DTD declarations are disabled", Severity: "SEVERITY_ERROR"}}
		}
		var issues validationErrors
		err = xsd.NewValidator(model).ErrorHandler(&issues).Validate(ctx, doc)
		if err == nil {
			return nil
		}
		if len(issues) == 0 {
			return []Error{{Message: err.Error(), Severity: "SEVERITY_ERROR"}}
		}
		return issues
	}}, nil
}

type validationErrors []Error

func (issues *validationErrors) Handle(_ context.Context, err error) {
	e := Error{Message: err.Error(), Severity: "SEVERITY_ERROR"}
	if d, ok := errors.AsType[*xsd.ValidationError](err); ok {
		e.Row = d.Line
	}
	*issues = append(*issues, e)
}

type schemaFiles struct{ read func(string) ([]byte, error) }

func (*schemaFiles) Open(string) (fs.File, error) { return nil, fs.ErrInvalid }

func (f *schemaFiles) ReadFile(uri string) ([]byte, error) {
	if f.read == nil {
		return nil, fs.ErrPermission
	}
	return f.read(uri)
}

// Helium compiles a single root. Supply the configured schema set as an
// in-memory schema with imports for named namespaces and includes otherwise.
func collection(files []string, read func(string) ([]byte, error)) ([]byte, error) {
	type reference struct {
		XMLName   xml.Name
		Namespace string `xml:"namespace,attr,omitempty"`
		Location  string `xml:"schemaLocation,attr"`
	}
	var set struct {
		XMLName xml.Name    `xml:"http://www.w3.org/2001/XMLSchema schema"`
		Refs    []reference `xml:",any"`
	}
	for _, uri := range files {
		data, err := read(uri)
		if err != nil {
			return nil, err
		}
		var schema struct {
			Target string `xml:"targetNamespace,attr"`
		}
		if err := xml.Unmarshal(data, &schema); err != nil {
			return nil, err
		}
		name := "import"
		if schema.Target == "" {
			name = "include"
		}
		set.Refs = append(set.Refs, reference{xml.Name{Space: "http://www.w3.org/2001/XMLSchema", Local: name}, schema.Target, uri})
	}
	return xml.Marshal(set)
}
