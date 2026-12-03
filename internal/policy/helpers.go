package policy

import (
	"bytes"
	"encoding/json"
	"regexp"
)

func decodeJSON(raw []byte, v any) error {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		return err
	}
	return nil
}

func compile(expr string) (*regexp.Regexp, error) {
	return regexp.Compile(expr)
}
