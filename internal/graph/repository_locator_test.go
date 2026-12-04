package graph

import (
	"strings"
	"testing"
)

func TestRepositoryClassificationKeepsGitHubPagesAndOtherHostsDistinct(t *testing.T) {
	for _, tc := range []struct{ name, kind, address, want, path string }{
		{"browser root", "url", "https://GitHub.com/Example-Org/Code_One/", "repo", "Example-Org/Code_One"},
		{"HTTPS clone", "url", "https://github.com:443/Example-Org/Code_One.GIT", "repo", "Example-Org/Code_One"},
		{"SSH URL", "url", "ssh://git@GitHub.com:22/Example-Org/Code_One.git", "repo", "Example-Org/Code_One"},
		{"SSH remote", "url", "git@GitHub.com:Example-Org/Code_One.git", "repo", "Example-Org/Code_One"},
		{"pull request", "repo", "https://github.com/Example-Org/Code_One/pull/3", "url", ""},
		{"issue", "repo", "https://github.com/Example-Org/Code_One/issues/3", "url", ""},
		{"branch", "repo", "https://github.com/Example-Org/Code_One/tree/main", "url", ""},
		{"file", "repo", "https://github.com/Example-Org/Code_One/blob/main/README.md", "url", ""},
		{"release", "repo", "https://github.com/Example-Org/Code_One/releases/tag/v1", "url", ""},
		{"reserved topic", "repo", "https://github.com/Topics/go", "url", ""},
		{"reserved feature", "url", "https://github.com/features/actions", "url", ""},
		{"reserved settings", "url", "https://github.com/settings/profile", "url", ""},
		{"account page", "repo", "https://github.com/Example-Org", "url", ""},
		{"encoded path", "url", "https://github.com/Example-Org%2FCode_One", "url", ""},
		{"encoded segment", "url", "https://github.com/Example-Org/%43ode_One", "url", ""},
		{"traversal", "url", "https://github.com/Example-Org/../Code_One", "url", ""},
		{"dot repository", "url", "https://github.com/Example-Org/..", "url", ""},
		{"empty clone basename", "url", "https://github.com/Example-Org/.git", "url", ""},
		{"query", "url", "https://github.com/Example-Org/Code_One?tab=readme-ov-file", "url", ""},
		{"empty query", "url", "https://github.com/Example-Org/Code_One?", "url", ""},
		{"fragment", "url", "https://github.com/Example-Org/Code_One#readme", "url", ""},
		{"extra slash", "url", "https://github.com/Example-Org/Code_One//", "url", ""},
		{"bad owner", "url", "https://github.com/Example_Org/Code_One", "url", ""},
		{"ambiguous owner", "url", "https://github.com/Example--Org/Code_One", "url", ""},
		{"empty port", "url", "https://github.com:/Example-Org/Code_One", "url", ""},
		{"non-default port", "url", "https://github.com:444/Example-Org/Code_One", "url", ""},
		{"unexpected scheme", "url", "ftp://github.com/Example-Org/Code_One", "url", ""},
		{"non-git SSH login", "url", "ssh://alice@github.com/Example-Org/Code_One", "url", ""},
		{"spoofed host", "url", "https://github.com.example/Example-Org/Code_One", "url", ""},
		{"another forge", "repo", "https://git.example/Group/Team/Repo", "repo", ""},
		{"hostless path", "repo", "Example-Org/Code_One", "repo", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			in := SubjectInput{Ref: "anchor", Kind: tc.kind, Attrs: map[string]any{"url": tc.address, "title": "Original title"}}
			got := ClassifyRepositorySubject(in)
			path, _ := got.Attrs["path"].(string)
			if got.Kind != tc.want || path != tc.path || got.Attrs["url"] != tc.address ||
				got.Attrs["title"] != in.Attrs["title"] || got.Ref != in.Ref || in.Attrs["path"] != nil {
				t.Fatalf("classified %+v, input %+v", got, in)
			}
		})
	}
	byID := SubjectInput{ID: "sj_existing", Kind: "url", Attrs: map[string]any{"url": "https://github.com/Example-Org/Code_One"}}
	if got := ClassifyRepositorySubject(byID); got.Kind != "url" || got.Attrs["path"] != nil {
		t.Fatalf("by-id edit changed kind: %+v", got)
	}
}

func TestGitHubLocatorCredentialRedactionOnBothSidesOfClassification(t *testing.T) {
	const raw = "https://user:fake-secret@github.com/Example-Org/Code_One"
	const public = "https://github.com/Example-Org/Code_One"
	cat := MustDefault()
	for _, attrs := range []map[string]any{{"url": raw}, {"url": []string{raw}}} {
		in := SubjectInput{Kind: "url", Attrs: attrs}
		classified := ClassifyRepositorySubject(in)
		clean, err := cat.Kind(classified.Kind).Clean(classified.Attrs)
		if err != nil || clean["url"] != public || clean["credential"] != "user:fake-secret" {
			t.Fatalf("private store attrs: %+v, %v", clean, err)
		}
		redacted, names := cat.PublicAttrs(in.Kind, in.Attrs)
		if redacted["url"] != public || len(names) != 1 || names[0] != "credential" {
			t.Fatalf("public input attrs: %+v, names %+v", redacted, names)
		}
	}
	out := RedactToolText(`update_graph({"subjects":[{"kind":"url","attrs":{"url":"` + raw + `","credential":"another-secret"}}]})`)
	if !strings.Contains(out, public) || strings.Contains(out, "secret") {
		t.Fatalf("redacted receipt: %s", out)
	}
	page := ClassifyRepositorySubject(SubjectInput{Kind: "repo", Attrs: map[string]any{
		"url": raw + "/issues/3", "path": "Example-Org/Code_One", "vcs": "git", "credential": "fake-secret",
	}})
	clean, err := cat.Kind(page.Kind).Clean(page.Attrs)
	if err != nil || len(clean) != 1 || clean["url"] != public+"/issues/3" {
		t.Fatalf("converted detail URL leaked repo attributes: %+v, %v", clean, err)
	}
	for _, normalize := range []func(string) (string, error){NormalizeRepo, NormalizeURL} {
		if _, err := normalize("https://user:fake-secret%xx@github.com/Example-Org/Code_One"); err == nil || strings.Contains(err.Error(), "fake-secret") {
			t.Fatalf("invalid address was accepted or exposed credentials: %v", err)
		}
	}
}

func TestLegacyGitHubRepositoryKeyFoldsOnlyRepositoryRoots(t *testing.T) {
	for _, tc := range []struct {
		key, want string
		folded    bool
	}{
		{"github.com/Example-Org/Code_One", "github.com/example-org/code_one", true},
		{"github.com/Example-Org/Code_One/issues/9", "github.com/Example-Org/Code_One/issues/9", false},
		{"github.com.example/Example-Org/Code_One", "github.com.example/Example-Org/Code_One", false},
		{"git.example/Example-Org/Code_One", "git.example/Example-Org/Code_One", false},
	} {
		if key, folded := CanonicalGitHubRepositoryKey(tc.key); key != tc.want || folded != tc.folded {
			t.Errorf("canonical key for %q = %q, %v; want %q, %v", tc.key, key, folded, tc.want, tc.folded)
		}
	}
	// A subject supplied with several candidate addresses keeps its original
	// type. None of those addresses has been selected as this subject's identity.
	in := SubjectInput{Kind: "url", Attrs: map[string]any{"url": []string{"https://github.com/Example/First", "https://github.com/Example/Second"}}}
	if result := ClassifyRepositorySubject(in); result.Kind != in.Kind || result.Attrs["path"] != nil {
		t.Fatalf("classification picked one of multiple addresses: %+v", result)
	}
}
