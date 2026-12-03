package registry

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
)

func Load(path string) (*Registry, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("open registry: %w", err)
	}
	defer file.Close()
	return Decode(file)
}

func Decode(reader io.Reader) (*Registry, error) {
	decoder := json.NewDecoder(reader)
	decoder.DisallowUnknownFields()
	var reg Registry
	if err := decoder.Decode(&reg); err != nil {
		return nil, fmt.Errorf("decode registry: %w", err)
	}
	if err := validate(&reg); err != nil {
		return nil, fmt.Errorf("invalid registry: %w", err)
	}
	return &reg, nil
}

type fingerprint struct {
	ID      string   `json:"id"`
	Version string   `json:"version"`
	Scopes  []string `json:"scopes"`
}

func (t Tool) Fingerprint() string {
	payload, err := json.Marshal(fingerprint{
		ID:      t.ID,
		Version: t.Version,
		Scopes:  t.RequiredScopes,
	})
	if err != nil {
		panic(err)
	}
	sum := sha256.Sum256(payload)
	return hex.EncodeToString(sum[:])
}
