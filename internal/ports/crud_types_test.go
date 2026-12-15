package ports

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestCRUDRejectsIncompatibleTypes(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "incompatible.go")
	overlay := filepath.Join(dir, "overlay.json")

	source := `package ports
func incompatibleCRUDArguments(tag TagCRUD, draft DraftCRUD, items []CRUDItem[Draft,DraftCriteria,DraftOpts]) {
 tag.Update(nil, Filter[DraftCriteria]{}, Draft{}, Opts[LearnerOpts]{})
 draft.UpdateMany(nil, []CRUDItem[LearnerRecord,LearnerCriteria,LearnerOpts]{})
 _ = items
}
`
	if err := os.WriteFile(src, []byte(source), 0600); err != nil {
		t.Fatal(err)
	}

	cwd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}

	mapping, err := json.Marshal(struct{ Replace map[string]string }{Replace: map[string]string{filepath.Join(cwd, "crud_incompatible_probe_test.go"): src}})
	if err != nil {
		t.Fatal(err)
	}

	if err = os.WriteFile(overlay, mapping, 0600); err != nil {
		t.Fatal(err)
	}

	cmd := exec.CommandContext(t.Context(), "go", "test", "-vet=off", "-overlay", overlay, "-run", "^$", ".")

	output, err := cmd.CombinedOutput()
	if err == nil {
		t.Fatal("компилятор принял несовместимые типы")
	}

	for _, expected := range []string{"Filter[DraftCriteria]", "cannot use Draft{}", "Opts[LearnerOpts]", "[]CRUDItem[LearnerRecord, LearnerCriteria, LearnerOpts]"} {
		if !strings.Contains(string(output), expected) {
			t.Errorf("нет диагностики %q: %s", expected, output)
		}
	}
}
