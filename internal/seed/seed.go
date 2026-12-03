// Package seed generates the deterministic demonstration workspace:
// the source/citation registry and the local mock fixture.
package seed

import (
	"fmt"
	"os"
	"time"

	"github.com/lsafjasf/20261204/licenseaudit/internal/mock"
	"github.com/lsafjasf/20261204/licenseaudit/internal/model"
	"github.com/lsafjasf/20261204/licenseaudit/internal/store"
)

// Scenario bundles the seeded registry and mock fixture.
type Scenario struct {
	Registry model.Registry
	Fixture  *mock.Fixture
}

// BuildScenario constructs the full deterministic scenario.
func BuildScenario() Scenario {
	reg := buildRegistry()
	fx := buildFixture(reg)
	return Scenario{Registry: reg, Fixture: fx}
}

// ReferenceAt returns the fixed audit instant for reproducible demos/tests.
func ReferenceAt() time.Time { return referenceAt }

// Write ensures the workspace tree and writes the registry + mock fixture.
// Ledger files (conflicts/exports) are never touched by seeding.
func Write(root string) (Scenario, error) {
	sc := BuildScenario()
	st := store.New(root)
	if err := st.EnsureDirs(); err != nil {
		return Scenario{}, err
	}
	if err := store.WriteJSONAtomic(st.RegistryPath(), &sc.Registry); err != nil {
		return Scenario{}, fmt.Errorf("write registry: %w", err)
	}
	if err := store.WriteJSONAtomic(st.MockFixturePath(), sc.Fixture); err != nil {
		return Scenario{}, fmt.Errorf("write mock fixture: %w", err)
	}
	return sc, nil
}

// Ensure loads the existing seed data when both input files are present;
// otherwise it writes the deterministic scenario. The returned bool reports
// whether seeding wrote fresh files.
func Ensure(root string) (Scenario, bool, error) {
	st := store.New(root)
	if _, err := os.Stat(st.RegistryPath()); err == nil {
		if _, err := os.Stat(st.MockFixturePath()); err == nil {
			reg, err := st.LoadRegistry()
			if err != nil {
				return Scenario{}, false, err
			}
			fx, err := mock.LoadFixture(st.MockFixturePath())
			if err != nil {
				return Scenario{}, false, err
			}
			return Scenario{Registry: *reg, Fixture: fx}, false, nil
		}
	}
	sc, err := Write(root)
	if err != nil {
		return Scenario{}, false, err
	}
	return sc, true, nil
}
