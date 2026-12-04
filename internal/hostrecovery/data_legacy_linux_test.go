package hostrecovery

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/sys/unix"
)

func TestLegacyDataOpenPinsOneChildAndRefusesSymlinks(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "original"), []byte("original"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("original", filepath.Join(dir, "link")); err != nil {
		t.Fatal(err)
	}
	parent, err := os.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer parent.Close()
	parentFD := int(parent.Fd())
	if fd, err := openLegacyDataEntry(parentFD, "link", unix.O_PATH, 0); !errors.Is(err, unix.ELOOP) {
		t.Fatalf("legacy open accepted a symlink: fd=%d, err=%v", fd, err)
	}
	if fd, err := openLegacyDataEntry(parentFD, "link", unix.O_CREAT|unix.O_EXCL|unix.O_WRONLY, 0o600); !errors.Is(err, unix.EEXIST) {
		t.Fatalf("exclusive create followed a symlink: fd=%d, err=%v", fd, err)
	}
	if fd, err := openLegacyDataEntry(parentFD, "original", unix.O_CREAT|unix.O_WRONLY, 0o600); !errors.Is(err, unix.EINVAL) {
		t.Fatalf("legacy create did not require exclusive creation: fd=%d, err=%v", fd, err)
	}
	if fd, err := openLegacyDataEntry(-1, "original", unix.O_RDONLY, 0); err == nil {
		t.Fatalf("legacy open did not need a mount ID: fd=%d", fd)
	}
	for _, name := range []string{"", ".", "..", "/original", "any/other", "../outside"} {
		if file, err := openDataEntry(parent, name, unix.O_PATH, 0); !errors.Is(err, unix.EINVAL) {
			t.Fatalf("private entry accepted %q: %v, %v", name, file, err)
		}
	}
	fd, err := openLegacyDataEntry(parentFD, "original", unix.O_RDONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	f := os.NewFile(uintptr(fd), "pinned source")
	defer f.Close()
	if err := os.Rename(filepath.Join(dir, "original"), filepath.Join(dir, "renamed")); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "original"), []byte("replacement"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got, err := io.ReadAll(f); err != nil || string(got) != "original" {
		t.Fatalf("descriptor changed to the replacement: %q, %v", got, err)
	}
}

func TestLegacyDataExchangeRecoversEitherDirectionFromAnInterruptedMove(t *testing.T) {
	type direction struct {
		name            string
		startCandidate  bool
		finishCandidate bool
		moves           int
	}
	for _, tc := range []direction{
		{"finish trial with live name missing", false, true, 1},
		{"finish trial with snapshot name missing", false, true, 2},
		{"restore old data with live name missing", false, false, 1},
		{"restore old data with snapshot name missing", false, false, 2},
		{"finish rollback with live name missing", true, false, 1},
		{"finish rollback with snapshot name missing", true, false, 2},
		{"finish trial after interrupted rollback with live name missing", true, true, 1},
		{"finish trial after interrupted rollback with snapshot name missing", true, true, 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			data := trialTestDataDir(t)
			putTrialData(t, data, "original data")
			id, err := PrepareData(t.Context(), data)
			if err != nil {
				t.Fatal(err)
			}
			putTrialData(t, id.SnapshotDir, "trial data")
			if tc.startCandidate {
				if err := ActivateData(id); err != nil {
					t.Fatal(err)
				}
			}
			parent, live, other, err := openDataSlots(id)
			if err != nil {
				t.Fatal(err)
			}
			defer parent.Close()
			spare := dataExchangePrefix + id.Trial.Token
			// Leave real on-disk partial placements that outlive a process.
			moves := [][2]string{{live, spare}, {other, live}}
			if err := finishDataMoves(parent, moves[:tc.moves]); err != nil {
				t.Fatal(err)
			}
			finish := RestoreData
			wantLive, wantOther := "original data", "trial data"
			if tc.finishCandidate {
				finish = ActivateData
				wantLive, wantOther = wantOther, wantLive
			}
			for range 2 {
				if err := finish(id); err != nil {
					t.Fatal(err)
				}
			}
			requireTrialData(t, data, wantLive)
			requireTrialData(t, id.SnapshotDir, wantOther)
			if _, err := os.Stat(filepath.Join(filepath.Dir(data), spare)); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("an interrupted exchange slot remains: %v", err)
			}
		})
	}
}

func TestLegacyDataExchangeDoesNotTouchAnUnrecognizedSpare(t *testing.T) {
	data := trialTestDataDir(t)
	putTrialData(t, data, "original data")
	id, err := PrepareData(t.Context(), data)
	if err != nil {
		t.Fatal(err)
	}
	putTrialData(t, id.SnapshotDir, "trial data")
	spare := filepath.Join(filepath.Dir(data), dataExchangePrefix+id.Trial.Token)
	putTrialData(t, spare, "unrelated data")
	for _, orient := range []func(DataIdentity) error{ActivateData, RestoreData} {
		if err := orient(id); err == nil {
			t.Fatal("an exchange admitted an unknown third tree")
		}
	}
	requireTrialData(t, data, "original data")
	requireTrialData(t, id.SnapshotDir, "trial data")
	requireTrialData(t, spare, "unrelated data")
}

func TestLegacyDataMoveRefusesAnOccupiedNameAndAnUnsyncableParent(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{"old", "occupied"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(name), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	parent, err := os.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer parent.Close()
	if err := finishDataMoves(parent, [][2]string{{"old", "occupied"}}); !errors.Is(err, unix.EEXIST) {
		t.Fatalf("an occupied name must prevent the first move: %v", err)
	}
	pathFD, err := unix.Open(dir, unix.O_PATH|unix.O_DIRECTORY|unix.O_CLOEXEC, 0)
	if err != nil {
		t.Fatal(err)
	}
	pathOnly := os.NewFile(uintptr(pathFD), dir)
	defer pathOnly.Close()
	if err := finishDataMoves(pathOnly, [][2]string{{"old", "new"}}); !errors.Is(err, unix.EBADF) {
		t.Fatalf("a directory that cannot be synced must never be changed: %v", err)
	}
	for _, name := range []string{"old", "occupied"} {
		if got, err := os.ReadFile(filepath.Join(dir, name)); err != nil || string(got) != name {
			t.Fatalf("a rejected move changed %q: %q, %v", name, got, err)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "new")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("a rejected move created the target: %v", err)
	}
}

func TestLegacyMountIdentityRequiresAValidKernelMountID(t *testing.T) {
	id, err := parseDataMountID("pos:\t0\nflags:\t010000000\nmnt_id:\t42\nino:\t123\n")
	if err != nil || id != 42 {
		t.Fatalf("valid descriptor metadata did not identify mount 42: %v, %v", id, err)
	}
	for _, info := range []string{"ino:\t42\n", "mnt_id: 0\n", "mnt_id: nope\n", "other_mnt_id: 42\n"} {
		if id, err := parseDataMountID(info); id != 0 || err == nil {
			t.Fatalf("accepted invalid descriptor metadata %q: %v, %v", info, id, err)
		}
	}
}
