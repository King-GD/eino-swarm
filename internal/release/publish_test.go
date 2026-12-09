package release

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPreflightRejectsADirtyVersionBeforeAnyUpload(t *testing.T) {
	called := false
	err := Preflight(Options{
		Version: "1.2.3-dirty",
		LookPath: func(string) (string, error) {
			called = true
			return "gh", nil
		},
	})
	if err == nil || called {
		t.Fatalf("err=%v called=%v", err, called)
	}
	if err := Preflight(Options{Version: "1.2.3", LookPath: func(string) (string, error) {
		return "", errors.New("missing")
	}}); err == nil || !strings.Contains(err.Error(), "gh") {
		t.Fatal(err)
	}
}

func TestAssetsRequireTheAPKAndAMacZip(t *testing.T) {
	dir := t.TempDir()
	if _, err := Assets(dir, "1.2.3"); err == nil || !strings.Contains(err.Error(), "apk") {
		t.Fatal(err)
	}
	apk := filepath.Join(dir, AndroidAPKName("v1.2.3"))
	if err := os.WriteFile(apk, []byte("apk"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Assets(dir, "1.2.3"); err == nil || !strings.Contains(err.Error(), "zip") {
		t.Fatal(err)
	}
	zip := filepath.Join(dir, "zwai-1.2.3-darwin-arm64.zip")
	if err := os.WriteFile(zip, []byte("zip"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "zwai-1.2.3-darwin-other.zip"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	got, err := Assets(dir, "1.2.3")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0] != apk || got[1] != zip {
		t.Fatalf("assets %v", got)
	}
}

func TestPublishCreatesAReleaseWithBothFiles(t *testing.T) {
	dir := writePair(t, "1.2.3")
	var calls []string
	err := Publish(Options{
		Version:  "v1.2.3",
		Dir:      dir,
		LookPath: func(string) (string, error) { return "gh", nil },
		Run: func(_ string, args ...string) (string, error) {
			calls = append(calls, strings.Join(args, " "))
			if strings.Contains(calls[len(calls)-1], "release view") && len(calls) == 1 {
				return "release not found", errors.New("exit 1")
			}
			if strings.HasPrefix(calls[len(calls)-1], "release view") {
				return `{"tagName":"v1.2.3","assets":[{"name":"zwai-1.2.3-android.apk","digest":"sha256:2d711642b726b04401627ca9fbac32f5c8530fb1903cc4db02258717921a4881"},{"name":"zwai-1.2.3-darwin-arm64.zip","digest":"sha256:2d711642b726b04401627ca9fbac32f5c8530fb1903cc4db02258717921a4881"}]}`, nil
			}
			return "", nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	joined := strings.Join(calls, "\n")
	if !strings.Contains(joined, "release create v1.2.3") || !strings.Contains(joined, "zwai-1.2.3-android.apk") || !strings.Contains(joined, "zwai-1.2.3-darwin-arm64.zip") {
		t.Fatalf("calls:\n%s", joined)
	}
	if strings.Contains(joined, "release delete") {
		t.Fatal("publish must not delete a release")
	}
}

func TestPublishUploadsOntoAnExistingReleaseAndFailsClosed(t *testing.T) {
	dir := writePair(t, "1.2.3")
	view := `{"tagName":"v1.2.3","assets":[{"name":"zwai-1.2.3-android.apk","digest":"sha256:2d711642b726b04401627ca9fbac32f5c8530fb1903cc4db02258717921a4881"}]}`
	err := Publish(Options{
		Version:  "1.2.3",
		Dir:      dir,
		LookPath: func(string) (string, error) { return "gh", nil },
		Run: func(_ string, args ...string) (string, error) {
			line := strings.Join(args, " ")
			if strings.HasPrefix(line, "release view") && strings.Contains(line, "tagName") && !strings.Contains(line, "assets") {
				return `{"tagName":"v1.2.3"}`, nil
			}
			if strings.HasPrefix(line, "release upload") {
				return "", nil
			}
			if strings.Contains(line, "assets") {
				return view, nil
			}
			return "", errors.New(line)
		},
	})
	if err == nil || !strings.Contains(err.Error(), "missing") {
		t.Fatal(err)
	}
}

func TestPublishStopsWhenTheUploadFails(t *testing.T) {
	dir := writePair(t, "2.0.0")
	verified := false
	err := Publish(Options{
		Version:  "2.0.0",
		Dir:      dir,
		LookPath: func(string) (string, error) { return "gh", nil },
		Run: func(_ string, args ...string) (string, error) {
			line := strings.Join(args, " ")
			if strings.Contains(line, "release delete") {
				t.Fatal("delete")
			}
			if strings.HasPrefix(line, "release view") {
				return `{"tagName":"v2.0.0","assets":[]}`, nil
			}
			if strings.HasPrefix(line, "release upload") {
				return "denied", errors.New("exit 1")
			}
			verified = true
			return "", nil
		},
	})
	if err == nil || verified {
		t.Fatalf("err=%v verified=%v", err, verified)
	}
}

func TestPublishDoesNotUploadWhenAFileIsMissing(t *testing.T) {
	err := Publish(Options{
		Version:  "1.2.3",
		Dir:      t.TempDir(),
		LookPath: func(string) (string, error) { return "gh", nil },
		Run: func(string, ...string) (string, error) {
			t.Fatal("gh must not run")
			return "", nil
		},
	})
	if err == nil {
		t.Fatal("missing apk")
	}
}

func TestPublishUploadsOnlyStagedInstallerEvenIfOriginalChanges(t *testing.T) {
	dir := writePair(t, "1.2.3")
	const name = "zwai-1.2.3-darwin-arm64.zip"
	original := filepath.Join(dir, name)
	if err := os.WriteFile(filepath.Join(dir, "zwai-1.2.3-darwin-amd64.zip"), []byte("other architecture"), 0o600); err != nil {
		t.Fatal(err)
	}
	digest := fmt.Sprintf("%x", sha256.Sum256([]byte("x")))
	var uploaded string
	err := Publish(Options{
		Version:        "1.2.3",
		Dir:            dir,
		Platform:       "macos",
		ExpectedSHA256: map[string]string{name: digest},
		LookPath:       func(string) (string, error) { return "gh", nil },
		Run: func(_ string, args ...string) (string, error) {
			switch args[1] {
			case "view":
				if uploaded == "" {
					if err := os.WriteFile(original, []byte("changed original"), 0o600); err != nil {
						t.Fatal(err)
					}
					return "release not found", errors.New("not found")
				}
				return fmt.Sprintf(`{"tagName":"v1.2.3","assets":[{"name":%q,"digest":%q}]}`, name, "sha256:"+digest), nil
			case "create":
				uploaded = args[len(args)-1]
				if filepath.Base(uploaded) != name || uploaded == original || len(args) != 8 {
					t.Fatalf("unexpected upload args: %v", args)
				}
				if data, err := os.ReadFile(uploaded); err != nil || string(data) != "x" {
					t.Fatalf("upload bytes %q, error %v", data, err)
				}
				return "", nil
			default:
				t.Fatalf("unexpected GitHub command: %v", args)
				return "", nil
			}
		},
	})
	if err != nil || uploaded == "" {
		t.Fatalf("uploaded %q, error %v", uploaded, err)
	}
	if _, err := os.Stat(filepath.Dir(uploaded)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("private staging was not cleaned: %v", err)
	}
}

func TestPublishRefusesChangedOrIncompleteExpectedInstallersBeforeGitHub(t *testing.T) {
	dir := writePair(t, "1.2.3")
	digest := fmt.Sprintf("%x", sha256.Sum256([]byte("x")))
	for _, tt := range []struct {
		name, platform, message string
		digests                 map[string]string
	}{
		{"changed bytes", "android", "differs from expected SHA-256", map[string]string{AndroidAPKName("1.2.3"): strings.Repeat("0", 64)}},
		{"missing name", "macos", "names must match", map[string]string{"other.zip": digest}},
		{"empty selection", "macos", "names must match", map[string]string{}},
		{"partial platform", "", "every installer", map[string]string{AndroidAPKName("1.2.3"): digest}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			err := Publish(Options{
				Version:        "1.2.3",
				Dir:            dir,
				Platform:       tt.platform,
				ExpectedSHA256: tt.digests,
				LookPath:       func(string) (string, error) { return "gh", nil },
				Run: func(string, ...string) (string, error) {
					t.Fatal("GitHub must not run before the staged bytes match the supplied digests")
					return "", nil
				},
			})
			if err == nil || !strings.Contains(err.Error(), tt.message) {
				t.Fatalf("error %v, want %q", err, tt.message)
			}
		})
	}
}

func TestCopyAcceptedAssetRefusesUnreadableSourceOrExistingTarget(t *testing.T) {
	dir := t.TempDir()
	missing := filepath.Join(dir, "missing")
	if err := copyAcceptedAsset(missing, filepath.Join(dir, "target"), ""); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("missing source: %v", err)
	}
	occupied := filepath.Join(dir, "occupied")
	if err := os.WriteFile(occupied, []byte("occupied"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := copyAcceptedAsset(occupied, occupied, ""); !errors.Is(err, os.ErrExist) {
		t.Fatalf("existing target: %v", err)
	}
	if err := copyAcceptedAsset(dir, filepath.Join(dir, "target"), ""); err == nil {
		t.Fatal("directory cannot be copied as an installer")
	}
}

func TestPublishReportsACreateFailureAndABadVerify(t *testing.T) {
	dir := writePair(t, "1.2.3")
	err := Publish(Options{
		Version:  "1.2.3",
		Dir:      dir,
		LookPath: func(string) (string, error) { return "gh", nil },
		Run: func(_ string, args ...string) (string, error) {
			line := strings.Join(args, " ")
			if strings.Contains(line, "release view") {
				return "permission denied", errors.New("exit 1")
			}
			return "", nil
		},
	})
	if err == nil || !strings.Contains(err.Error(), "view") {
		t.Fatal(err)
	}
	err = Publish(Options{
		Version:  "1.2.3",
		Dir:      dir,
		LookPath: func(string) (string, error) { return "gh", nil },
		Run: func(_ string, args ...string) (string, error) {
			line := strings.Join(args, " ")
			if strings.HasPrefix(line, "release view") && !strings.Contains(line, "assets") {
				return "release not found", errors.New("exit 1")
			}
			if strings.HasPrefix(line, "release create") {
				return "nope", errors.New("exit 1")
			}
			return "", nil
		},
	})
	if err == nil || !strings.Contains(err.Error(), "create") {
		t.Fatal(err)
	}
	err = Publish(Options{
		Version:  "1.2.3",
		Dir:      dir,
		LookPath: func(string) (string, error) { return "gh", nil },
		Run: func(_ string, args ...string) (string, error) {
			line := strings.Join(args, " ")
			if strings.Contains(line, "assets") {
				return "not-json", nil
			}
			if strings.HasPrefix(line, "release view") {
				return `{"tagName":"v1.2.3"}`, nil
			}
			return "", nil
		},
	})
	if err == nil || !strings.Contains(err.Error(), "verify") {
		t.Fatal(err)
	}
}

func TestRunCommandCapturesOutput(t *testing.T) {
	out, err := runCommand("sh", "-c", "echo ok")
	if err != nil || !strings.Contains(out, "ok") {
		t.Fatalf("out=%q err=%v", out, err)
	}
	if _, err := runCommand("sh", "-c", "echo no >&2; exit 1"); err == nil {
		t.Fatal("nonzero must fail")
	}
	if err := Publish(Options{Version: "1.2.3", Dir: t.TempDir()}); err == nil {
		t.Fatal("missing apk must fail before upload")
	}
}

func writePair(t *testing.T, version string) string {
	t.Helper()
	dir := t.TempDir()
	for _, name := range []string{AndroidAPKName(version), "zwai-" + version + "-darwin-arm64.zip"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}
