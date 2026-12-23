package brand

import (
	"bytes"
	"encoding/xml"
	"errors"
	"io"
)

// isSVG reports whether data is a well-formed XML document whose root is
// an SVG element.
func isSVG(data []byte) bool {
	dec := xml.NewDecoder(bytes.NewReader(data))
	root := ""
	for {
		t, err := dec.Token()
		if errors.Is(err, io.EOF) {
			return root == "svg"
		}
		if err != nil {
			return false
		}
		if e, ok := t.(xml.StartElement); ok && root == "" {
			root = e.Name.Local
		}
	}
}
