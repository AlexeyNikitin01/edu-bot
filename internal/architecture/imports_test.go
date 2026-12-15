package architecture

import (
	"bytes"
	"encoding/json"
	"io"
	"os/exec"
	"strings"
	"testing"
)

type packageInfo struct {
	ImportPath string
	Imports    []string
	Standard   bool
	DepOnly    bool
}

func TestEntryPointHasNoLegacyStorage(t *testing.T) {
	command := exec.Command("go", "list", "-deps", "./cmd")
	command.Dir = "../.."
	out, err := command.Output()
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range strings.Fields(string(out)) {
		if path == "bot/internal/adapters/postgres/edu" || strings.HasPrefix(path, "bot/internal/repo/") || strings.Contains(path, "sqlboiler") {
			t.Errorf(" legacy-зависимость в рабочей сборке: %s", path)
		}
	}
}

func TestCoreImports(t *testing.T) {
	command := exec.Command("go", "list", "-json", "-deps", "./internal/domain/...", "./internal/application/...")
	command.Dir = "../.."
	data, err := command.Output()
	if err != nil {
		if failed, ok := err.(*exec.ExitError); ok {
			t.Fatalf("go list: %s", failed.Stderr)
		}
		t.Fatal(err)
	}
	packages := make(map[string]packageInfo)
	reader := json.NewDecoder(bytes.NewReader(data))
	for {
		var pkg packageInfo
		if err = reader.Decode(&pkg); err == io.EOF {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		packages[pkg.ImportPath] = pkg
	}
	for path, pkg := range packages {
		if pkg.DepOnly {
			continue
		}
		t.Run(path, func(t *testing.T) {
			seen := map[string]bool{}
			var visit func(string, string)
			visit = func(from, dependency string) {
				if seen[dependency] {
					return
				}
				seen[dependency] = true
				info := packages[dependency]
				if info.Standard {
					return
				}
				isDomain := strings.HasPrefix(dependency, "bot/internal/domain/")
				isApplication := strings.HasPrefix(dependency, "bot/internal/application/")
				rootIsDomain := strings.HasPrefix(path, "bot/internal/domain")
				if !isDomain && !isApplication || rootIsDomain && isApplication {
					t.Errorf("запрещённая зависимость: %s → %s", from, dependency)
					return
				}
				for _, child := range info.Imports {
					visit(dependency, child)
				}
			}
			for _, dependency := range pkg.Imports {
				visit(path, dependency)
			}
		})
	}
}
