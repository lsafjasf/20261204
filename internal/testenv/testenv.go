// Package testenv wires a seeded temp workspace, in-process mock and
// service for Go tests.
package testenv

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/lsafjasf/20261204/indexhealth/internal/mock"
	"github.com/lsafjasf/20261204/indexhealth/internal/seed"
	"github.com/lsafjasf/20261204/indexhealth/internal/service"
)

// Env is an isolated test environment.
type Env struct {
	T       *testing.T
	Root    string
	Reports string
	Svc     *service.Service
	Mock    *mock.Server
}

// New seeds a defective scenario under t.TempDir and starts the local mock.
func New(t *testing.T) *Env {
	t.Helper()
	dir := t.TempDir()
	root := filepath.Join(dir, "data")
	reports := filepath.Join(dir, "reports")
	if err := seed.Write(root); err != nil {
		t.Fatalf("seed.Write: %v", err)
	}
	mockServer, err := mock.StartFile(mock.DefaultFixturePath(root))
	if err != nil {
		t.Fatalf("mock.StartFile: %v", err)
	}
	t.Cleanup(mockServer.Close)
	svc := service.New(root, reports, mockServer.URL())
	if err := svc.Mock.Ping(context.Background()); err != nil {
		t.Fatalf("mock ping: %v", err)
	}
	return &Env{T: t, Root: root, Reports: reports, Svc: svc, Mock: mockServer}
}

// Ctx returns a background context for tests.
func (e *Env) Ctx() context.Context { return context.Background() }
