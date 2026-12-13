package memory

import (
	"os"
	"path/filepath"
	"testing"
)

func TestDemotionCannotDeleteTheOnlyCopyThroughANoteAlias(t *testing.T) {
	store := NewLimited(t.TempDir(), 1000, 200)
	const name = "source-facts"
	const text = "Keep the entire original statement."
	path := store.skillPath(name)
	if err := os.MkdirAll(filepath.Dir(path), dirPerm); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), filePerm); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(path, store.memoryPath()); err != nil {
		t.Skip(err)
	}
	writer, changes := reclassifyToolset(t, store)
	out := run(t, writer, map[string]any{"action": "demote", "name": name, "content": text})
	if out["success"] != false || out["changed"] != false || len(*changes) != 0 {
		t.Errorf("aliased destination accepted: %v %+v", out, *changes)
	}
	assertNotes(t, store, text)
	if skill, err := store.ReadSkill(name); err != nil || skill.Body != text {
		t.Fatalf("lost source: %+v %v", skill, err)
	}
}

func TestPromotionRefusesAliasedSkillPaths(t *testing.T) {
	for _, component := range []string{"root", "skills", "directory", "document"} {
		t.Run(component, func(t *testing.T) {
			store := NewLimited(filepath.Join(t.TempDir(), "memory"), 1000, 200)
			const text = "Preserve this note until a separate skill exists."
			const name = "retained-facts"
			if _, _, err := store.Add(text); err != nil {
				t.Fatal(err)
			}
			if _, err := store.WriteSkill(name, "use retained facts", text); err != nil {
				t.Fatal(err)
			}
			path := store.skillPath(name)
			alias := map[string]string{"root": store.Dir(), "skills": store.skillsDir(), "directory": filepath.Dir(path), "document": path}[component]
			if err := os.Rename(alias, alias+"-original"); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(alias+"-original", alias); err != nil {
				t.Skip(err)
			}
			if result, err := store.PromoteNote(text, name, "use retained facts", text); err == nil || result.Changed {
				t.Errorf("promoted to a link: %+v %v", result, err)
			}
			assertNotes(t, store, text)
		})
	}
}

func TestMemoryWritesNeverTruncateAnOccupiedTemporary(t *testing.T) {
	for _, kind := range []string{"symlink", "hardlink", "ordinary"} {
		t.Run(kind, func(t *testing.T) {
			store := NewLimited(t.TempDir(), 1000, 200)
			const text = "The original is still needed."
			if _, _, err := store.Add(text); err != nil {
				t.Fatal(err)
			}
			temp := store.memoryPath() + ".tmp"
			other := filepath.Join(store.Dir(), "other")
			if kind == "ordinary" {
				other = temp
			}
			if err := os.WriteFile(other, []byte("unrelated"), filePerm); err != nil {
				t.Fatal(err)
			}
			if kind != "ordinary" {
				link := os.Link
				if kind == "symlink" {
					link = os.Symlink
				}
				if err := link(other, temp); err != nil {
					t.Skip(err)
				}
			}
			if _, _, err := store.Add("Another entry."); err == nil {
				t.Error("occupied temporary accepted")
			}
			if body, err := os.ReadFile(other); err != nil || string(body) != "unrelated" {
				t.Errorf("unrelated content changed: %q %v", body, err)
			}
			assertNotes(t, store, text)
		})
	}
}
