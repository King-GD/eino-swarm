package graph

import (
	"maps"
	"net/url"
	"regexp"
	"strings"
)

// These names define a public locator format. Classification does not contact
// the forge, resolve redirects, or establish that a repository exists.
const gitHubLocatorHost = "github.com"

var (
	gitHubOwner = regexp.MustCompile(`^[A-Za-z0-9](?:[A-Za-z0-9-]{0,37}[A-Za-z0-9])?$`)
	gitHubRepo  = regexp.MustCompile(`^[A-Za-z0-9_.-]+$`)
)

func gitHubSiteRoute(owner string) bool {
	switch strings.ToLower(owner) {
	case "about", "account", "apps", "blog", "business", "collections", "contact", "customer-stories",
		"dashboard", "education", "enterprise", "events", "explore", "features", "github-copilot",
		"issues", "join", "login", "logout", "marketplace", "new", "notifications", "organizations",
		"orgs", "password_reset", "pricing", "pulls", "readme", "search", "security", "sessions",
		"settings", "signup", "site", "solutions", "sponsors", "stafftools", "team", "topics", "trending", "users":
		return true
	default:
		return false
	}
}

func gitHubLocatorPath(address string) (path string, web bool) {
	address = strings.TrimSpace(address)
	if !strings.Contains(address, "://") {
		// Clean strips the conventional git login from a stored SCP remote.
		host, path, ok := strings.Cut(strings.TrimPrefix(address, "git@"), ":")
		if !ok || !strings.EqualFold(host, gitHubLocatorHost) || strings.HasPrefix(path, "/") {
			return "", false
		}
		return "/" + path, false
	}
	u, err := url.Parse(address)
	if err != nil || !strings.EqualFold(u.Hostname(), gitHubLocatorHost) {
		return "", false
	}
	port := u.Port()
	if port == "" && !strings.EqualFold(u.Host, gitHubLocatorHost) {
		return "", false
	}
	switch u.Scheme {
	case "http":
		web = port == "" || port == "80"
	case "https":
		web = port == "" || port == "443"
	case "ssh":
		if (port != "" && port != "22") || (u.User != nil && u.User.Username() != "git") {
			return "", false
		}
	default:
		return "", false
	}
	if !web && u.Scheme != "ssh" {
		return "", false
	}
	if u.RawQuery != "" || u.ForceQuery || strings.Contains(address, "#") || u.EscapedPath() != u.Path {
		return "", web
	}
	return u.Path, web
}

func gitHubRepositoryPath(path string) string {
	owner, repo, ok := strings.Cut(strings.TrimSuffix(strings.TrimPrefix(path, "/"), "/"), "/")
	if !ok || !gitHubOwner.MatchString(owner) || strings.Contains(owner, "--") || gitHubSiteRoute(owner) {
		return ""
	}
	if strings.HasSuffix(strings.ToLower(repo), ".git") {
		repo = repo[:len(repo)-len(".git")]
	}
	if repo == "." || repo == ".." || !gitHubRepo.MatchString(repo) {
		return ""
	}
	return owner + "/" + repo
}

// CanonicalGitHubRepositoryKey folds a normalized GitHub root key. Other
// forges and non-root keys keep their existing case-sensitive identity.
func CanonicalGitHubRepositoryKey(key string) (string, bool) {
	path, ok := strings.CutPrefix(key, gitHubLocatorHost)
	if !ok || !strings.HasPrefix(path, "/") || gitHubRepositoryPath(path) == "" {
		return key, false
	}
	return strings.ToLower(key), true
}

// ClassifyRepositorySubject applies the same address rule to new graph
// subjects from tools, deterministic replay, and manual corrections. Explicit
// edits keep their existing kind and ids. The input map remains untouched so
// older request hashes and source citations can still be replayed.
func ClassifyRepositorySubject(in SubjectInput) SubjectInput {
	if in.ID != "" || (in.Kind != "url" && in.Kind != "repo") {
		return in
	}
	addresses, err := toStrings(in.Attrs["url"])
	if err != nil || len(addresses) != 1 {
		return in
	}
	path, web := gitHubLocatorPath(addresses[0])
	if root := gitHubRepositoryPath(path); root != "" {
		in.Kind, in.Attrs = "repo", maps.Clone(in.Attrs)
		// The observed locator supplies the display path, including the original
		// name spelling. Other metadata remains available to the regular writer.
		in.Attrs["path"] = root
	} else if in.Kind == "repo" && web {
		in.Kind, in.Attrs = "url", maps.Clone(in.Attrs)
		delete(in.Attrs, "path")
		delete(in.Attrs, "vcs")
		delete(in.Attrs, "credential")
	}
	return in
}
