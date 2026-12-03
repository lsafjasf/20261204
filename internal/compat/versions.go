package compat

import (
	"time"

	"github.com/lsafjasf/20261204/contractgate/internal/contract"
	"github.com/lsafjasf/20261204/contractgate/internal/mockdata"
)

// VersionEntry is one legacy actor version record written to JSON.
type VersionEntry struct {
	ID             string `json:"id"`
	Name           string `json:"name"`
	Kind           string `json:"kind"`
	Version        string `json:"version"`
	Language       string `json:"language,omitempty"`
	Owner          string `json:"owner,omitempty"`
	Team           string `json:"team,omitempty"`
	TargetContract string `json:"target_contract"`
	UpdatedAt      string `json:"updated_at,omitempty"`
}

// VersionsFile is the standalone JSON file that records the versions of the
// old prompts, callers and parsers detected before contract publication.
type VersionsFile struct {
	GeneratedAt time.Time      `json:"generated_at"`
	Toolchain   string         `json:"toolchain"`
	Contract    ContractCoords `json:"contract"`
	Prompts     []VersionEntry `json:"prompts"`
	Callers     []VersionEntry `json:"callers"`
	Parsers     []VersionEntry `json:"parsers"`
	Counts      map[string]int `json:"counts"`
}

// ContractCoords pins the old and new contract coordinates.
type ContractCoords struct {
	ID         string `json:"id"`
	OldVersion string `json:"old_version"`
	NewVersion string `json:"new_version"`
	OldCoord   string `json:"old_coordinate"`
	NewCoord   string `json:"new_coordinate"`
}

// BuildVersions assembles the version manifest from the mock bundle.
func BuildVersions(b *mockdata.Bundle, v1, v2 *contract.Contract) VersionsFile {
	vf := VersionsFile{
		GeneratedAt: time.Now().UTC(),
		Toolchain:   "go1.24 stdlib (build with /home/hj/go124/go/bin/go)",
		Contract: ContractCoords{
			ID:         v1.ID,
			OldVersion: v1.Version,
			NewVersion: v2.Version,
			OldCoord:   v1.FullName(),
			NewCoord:   v2.FullName(),
		},
		Prompts: make([]VersionEntry, 0, len(b.Prompts)),
		Callers: make([]VersionEntry, 0, len(b.Callers)),
		Parsers: make([]VersionEntry, 0, len(b.Parsers)),
		Counts:  map[string]int{},
	}
	for _, a := range b.Prompts {
		vf.Prompts = append(vf.Prompts, toEntry(a))
	}
	for _, a := range b.Callers {
		vf.Callers = append(vf.Callers, toEntry(a))
	}
	for _, a := range b.Parsers {
		vf.Parsers = append(vf.Parsers, toEntry(a))
	}
	vf.Counts["prompts"] = len(vf.Prompts)
	vf.Counts["callers"] = len(vf.Callers)
	vf.Counts["parsers"] = len(vf.Parsers)
	vf.Counts["total"] = len(vf.Prompts) + len(vf.Callers) + len(vf.Parsers)
	return vf
}

func toEntry(a mockdata.Actor) VersionEntry {
	return VersionEntry{
		ID: a.ID, Name: a.Name, Kind: a.Kind, Version: a.Version,
		Language: a.Language, Owner: a.Owner, Team: a.Team,
		TargetContract: a.TargetContract, UpdatedAt: a.UpdatedAt,
	}
}
