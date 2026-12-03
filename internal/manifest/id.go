package manifest

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
)

// ComputeID returns a stable content hash covering the checklist content
// (template, model, tools, schemas, thresholds and owners). Publish and
// rollback of the same manifest content always share the same ID.
func (m *Manifest) ComputeID() (string, error) {
	core := struct {
		APIVersion string   `json:"apiVersion"`
		Kind       string   `json:"kind"`
		Metadata   Metadata `json:"metadata"`
		Spec       Spec     `json:"spec"`
	}{
		APIVersion: m.APIVersion,
		Kind:       m.Kind,
		Metadata:   m.Metadata,
		Spec:       m.Spec,
	}
	data, err := json.Marshal(core)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(data)
	return "man-" + hex.EncodeToString(sum[:16]), nil
}
