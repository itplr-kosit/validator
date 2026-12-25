package schema

import (
	"bytes"
	"fmt"
	"regexp"

	"golang.org/x/text/encoding"
	"golang.org/x/text/encoding/ianaindex"
	"golang.org/x/text/encoding/unicode"
	"golang.org/x/text/encoding/unicode/utf32"
)

var encodingDecl = regexp.MustCompile(`encoding\s*=\s*["']([a-zA-Z0-9._-]+)["']`)

// asUTF8 handles XML encodings for the UTF-8-only schema engine. The original
// input stays intact for hashing and transformations. Suppress the encoding
// pseudo-attribute after transcoding, keeping its length for source positions.
func asUTF8(data []byte) ([]byte, error) {
	var enc encoding.Encoding
	switch {
	case bytes.HasPrefix(data, []byte("\x00\x00\xfe\xff")), bytes.HasPrefix(data, []byte("\x00\x00\x00<")):
		enc = utf32.UTF32(utf32.BigEndian, utf32.UseBOM)
	case bytes.HasPrefix(data, []byte("\xff\xfe\x00\x00")), bytes.HasPrefix(data, []byte("<\x00\x00\x00")):
		enc = utf32.UTF32(utf32.LittleEndian, utf32.UseBOM)
	case bytes.HasPrefix(data, []byte("\xff\xfe")), bytes.HasPrefix(data, []byte("<\x00?\x00")):
		enc = unicode.UTF16(unicode.LittleEndian, unicode.UseBOM)
	case bytes.HasPrefix(data, []byte("\xfe\xff")), bytes.HasPrefix(data, []byte("\x00<\x00?")):
		enc = unicode.UTF16(unicode.BigEndian, unicode.UseBOM)
	}
	if enc != nil {
		var err error
		data, err = enc.NewDecoder().Bytes(data)
		if err != nil {
			return nil, err
		}
	}
	if len(data) < 6 || !bytes.HasPrefix(data, []byte("<?xml")) || !bytes.ContainsAny(data[5:6], " \t\n\r") {
		return data, nil
	}
	end := bytes.Index(data, []byte("?>"))
	if end < 0 {
		return data, nil
	}
	decl := encodingDecl.FindSubmatchIndex(data[:end])
	if decl == nil {
		return data, nil
	}
	if enc == nil {
		name := data[decl[2]:decl[3]]
		if bytes.EqualFold(name, []byte("UTF-8")) {
			return data, nil
		}
		enc, err := ianaindex.IANA.Encoding(string(name))
		if err != nil || enc == nil {
			return nil, fmt.Errorf("unsupported XML encoding %q", name)
		}
		data, err = enc.NewDecoder().Bytes(data)
		if err != nil {
			return nil, err
		}
	}
	if len(data) < end {
		return nil, fmt.Errorf("inconsistent XML encoding declaration")
	}
	for i := decl[0]; i < decl[1]; i++ {
		if data[i] != '\r' && data[i] != '\n' {
			data[i] = ' '
		}
	}
	return data, nil
}
