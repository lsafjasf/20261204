package store

import (
	"embed"
	"encoding/json"
	"fmt"

	"promptgate/internal/model"
)

//go:embed seed/templates.json
var seedFS embed.FS

func SeedTemplates() ([]model.Template, error) {
	raw, err := seedFS.ReadFile("seed/templates.json")
	if err != nil {
		return nil, err
	}
	var seeds []model.Template
	if err := json.Unmarshal(raw, &seeds); err != nil {
		return nil, fmt.Errorf("parse seed templates: %w", err)
	}
	return seeds, nil
}
