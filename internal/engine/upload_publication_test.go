package engine

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	goruntime "runtime"
	"testing"
)

func TestFailedUploadDoesNotLeaveBytesOrClaimAnotherFile(t *testing.T) {
	for _, fault := range []string{"copy", "metadata", "replace", "directory", "removed", "workspace"} {
		t.Run(fault, func(t *testing.T) {
			eng := newTestEngine(t)
			thread, err := eng.CreateThread("Files", "", "")
			if err != nil {
				t.Fatal(err)
			}
			root := eng.TaskFileDir(thread.ID)
			folder := filepath.Join(root, uploadsDir)
			expected := filepath.Join(folder, "item.txt")
			previous := filepath.Join(root, "prior")
			if fault == "metadata" {
				if err := eng.Store().DB().Exec("CREATE TRIGGER refuse_entry BEFORE INSERT ON attachments BEGIN SELECT RAISE(ABORT, 'store refused'); END").Error; err != nil {
					t.Fatal(err)
				}
			}
			copyFailure := errors.New("incomplete copy")
			called := false
			attachment, err := eng.SaveUpload(thread.ID, "item.txt", func(destination io.Writer) error {
				called = true
				if _, err := io.WriteString(destination, "partial"); err != nil {
					t.Fatal(err)
				}
				switch fault {
				case "copy":
					return copyFailure
				case "workspace":
					if err := os.Rename(root, root+"-old"); err != nil {
						t.Fatal(err)
					}
					if err := os.Mkdir(root, 0o700); err != nil {
						t.Fatal(err)
					}
					expected = filepath.Join(root+"-old", uploadsDir, "item.txt")
				case "removed":
					if err := os.Remove(expected); err != nil {
						t.Fatal(err)
					}
				case "replace", "directory":
					if fault == "replace" {
						if err := os.Rename(expected, previous); err != nil {
							t.Fatal(err)
						}
					} else {
						if err := os.Rename(folder, previous); err != nil {
							t.Fatal(err)
						}
						if err := os.Mkdir(folder, 0o700); err != nil {
							t.Fatal(err)
						}
					}
					if err := os.WriteFile(expected, []byte("unrelated"), 0o600); err != nil {
						t.Fatal(err)
					}
				}
				return nil
			})
			if !called || attachment != nil || err == nil || (fault == "copy" && !errors.Is(err, copyFailure)) {
				t.Errorf("unexpected upload result: called=%v, attachment=%+v err=%v", called, attachment, err)
			}
			if rows, err := eng.Store().ListAttachments(thread.ID); err != nil || len(rows) != 0 {
				t.Errorf("failed upload registered a file: %v, %v", rows, err)
			}
			if fault == "directory" || fault == "replace" {
				if body, err := os.ReadFile(expected); err != nil || string(body) != "unrelated" {
					t.Errorf("rollback touched the replacement: %q, %v", body, err)
				}
				if fault == "directory" {
					if _, err := os.Lstat(filepath.Join(previous, "item.txt")); !os.IsNotExist(err) {
						t.Errorf("file left in original directory: %v", err)
					}
				}
			} else if _, err := os.Lstat(expected); !os.IsNotExist(err) {
				t.Errorf("failed upload left a visible file: %v", err)
			}
		})
	}
}

func TestUploadConflictsCannotTruncateAnExistingEntry(t *testing.T) {
	eng := newTestEngine(t)
	thread, err := eng.CreateThread("Names", "", "")
	if err != nil {
		t.Fatal(err)
	}
	folder := filepath.Join(eng.TaskFileDir(thread.ID), uploadsDir)
	for _, name := range []string{"item", "item-2"} {
		if err := os.Mkdir(filepath.Join(folder, name), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	dir, err := os.OpenRoot(folder)
	if err != nil {
		t.Fatal(err)
	}
	file, saved, err := createUpload(dir, "item", 2)
	if err != nil {
		t.Fatal(err)
	}
	info, err := file.Stat()
	if err != nil || saved == "item" || saved == "item-2" || (goruntime.GOOS != "windows" && info.Mode().Perm()&0o077 != 0) {
		t.Fatalf("fallback %q: %v, %v", saved, info, err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
	if err := dir.Close(); err != nil {
		t.Fatal(err)
	}
	if err := discardUpload(dir, saved, info); err == nil {
		t.Fatal("cleanup treated an unreadable directory as a missing file")
	}
	if _, err := eng.SaveUpload(thread.ID, "invalid\x00name", writeUpload("unused")); err == nil {
		t.Fatal("unusable name was accepted")
	}
	if err := os.Rename(folder, folder+"-old"); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(folder+"-old", folder); err != nil {
		t.Fatal(err)
	}
	if _, err := eng.SaveUpload(thread.ID, "item", writeUpload("unused")); err == nil {
		t.Fatal("linked directory was accepted")
	}
}

func TestUploadCannotPublishAfterWorkspaceAccessIsRevoked(t *testing.T) {
	if goruntime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("needs unprivileged POSIX permissions")
	}
	eng := newTestEngine(t)
	thread, err := eng.CreateThread("Permissions", "", "")
	if err != nil {
		t.Fatal(err)
	}
	workspace := eng.TaskFileDir(thread.ID)
	folder := filepath.Join(workspace, uploadsDir)
	for _, step := range []struct {
		dir  string
		mode os.FileMode
	}{{folder, 0}, {workspace, 0o500}, {workspace, 0}} {
		if step.mode == 0o500 {
			if err := os.Remove(folder); err != nil {
				t.Fatal(err)
			}
		}
		if err := os.Chmod(step.dir, step.mode); err != nil {
			t.Fatal(err)
		}
		_, saveErr := eng.SaveUpload(thread.ID, "locked", writeUpload("unused"))
		if err := os.Chmod(step.dir, 0o700); err != nil {
			t.Fatal(err)
		}
		if saveErr == nil {
			t.Errorf("saved despite mode %o on %s", step.mode, step.dir)
		}
	}
}
