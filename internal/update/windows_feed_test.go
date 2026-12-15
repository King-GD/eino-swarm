package update

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"
)

func windowsRelease(version, arch string) releaseDoc {
	name := WindowsAssetName(version, arch)
	root := "https://github.com/" + ReleaseRepo + "/releases/"
	return releaseDoc{
		TagName: "v" + version, HTMLURL: root + "tag/v" + version,
		Assets: []releaseAsset{{Name: name, URL: root + "download/v" + version + "/" + name}},
	}
}

func TestWindowsFindsItsOwnZipWhenOtherPlatformsShipLater(t *testing.T) {
	for _, arch := range []string{"amd64", "arm64"} {
		t.Run(arch, func(t *testing.T) {
			latest := windowsRelease("3.0.0", "amd64")
			other := "arm64"
			if arch == "arm64" {
				other = "amd64"
			}
			latest.Assets[0].Name = DarwinAssetName("3.0.0", arch)
			draft, pre := windowsRelease("2.9.9", arch), windowsRelease("2.8.0", arch)
			draft.Draft, pre.Prerelease = true, true
			first := make([]releaseDoc, 100)
			first[0], first[1], first[2], first[3] = draft, pre, windowsRelease("2.5.0", other), windowsRelease("2.0.1", arch)
			second := []releaseDoc{windowsRelease("2.3.1", arch), windowsRelease("2.1.1", arch)}
			hits := 0
			svc := &Service{OS: "windows", Arch: arch, Current: "v1.0.0", Fetch: func(_ context.Context, raw string) (*http.Response, error) {
				hits++
				var body any
				switch raw {
				case LatestURL():
					body = latest
				case releasesURL + "?per_page=100&page=1":
					body = first
				case releasesURL + "?per_page=100&page=2":
					body = second
				default:
					t.Fatalf("unexpected request %s", raw)
				}
				b, err := json.Marshal(body)
				if err != nil {
					t.Fatal(err)
				}
				return jsonResponse(string(b)), nil
			}}
			for _, fresh := range []bool{true, false} {
				r := svc.Check(t.Context(), fresh)
				wire, _ := json.Marshal(r)
				if r.Status != "available" || r.Offer == nil || r.Offer.Version != "2.3.1" || r.Offer.AssetURL != second[0].Assets[0].URL || r.Offer.AssetName != second[0].Assets[0].Name || !strings.Contains(string(wire), "\"download_only\":true") {
					t.Fatalf("no matching Windows manual download: %s", wire)
				}
				if hits != 3 {
					t.Fatalf("unexpected cache or list requests: %d", hits)
				}
			}
			latest = windowsRelease("3.1.0", arch)
			if got := svc.Check(t.Context(), true); got.Offer == nil || got.Offer.Version != "3.1.0" || hits != 4 {
				t.Fatalf("fresh check: %+v (%d requests)", got, hits)
			}
			latest = windowsRelease("1.0.0", arch)
			if got := svc.Check(t.Context(), true); got.Status != "current" || got.Offer != nil || hits != 5 {
				t.Fatalf("installed version: %+v", got)
			}
		})
	}
}

func TestWindowsNeverOffersADifferentDownloadOrAppliesAMacBundle(t *testing.T) {
	release := windowsRelease("1.2.4", "arm64")
	release.TagName = "1.2.4"
	if pickWindowsAsset("1.2.4", "arm64", release) != nil {
		t.Fatal("download tag differed from the release")
	}
	url := release.Assets[0].URL
	for _, raw := range []string{
		"", "https://example.org/release.zip", strings.Replace(url, ReleaseRepo, "foreign/other", 1),
		strings.Replace(url, "/v1.2.4/", "/v1.2.3/", 1), strings.Replace(url, "arm64", "amd64", 1),
		strings.Replace(url, "https:", "http:", 1), url + "?other", url + "#other", url + "/../elsewhere", url,
	} {
		row := windowsRelease("1.2.4", "arm64")
		row.Assets[0].URL = raw
		if raw == url {
			row.Assets = append(row.Assets, row.Assets[0])
		}
		doc, _ := json.Marshal(row)
		svc := &Service{OS: "windows", Arch: "arm64", Current: "1.2.3", Fetch: func(_ context.Context, u string) (*http.Response, error) {
			if u == LatestURL() {
				return jsonResponse(string(doc)), nil
			}
			return jsonResponse("[" + string(doc) + "]"), nil
		}}
		if r := svc.Check(t.Context(), true); r.Status != "current" || r.Offer != nil {
			t.Fatalf("unsafe or ambiguous download %q: %+v", raw, r)
		}
	}
	for _, arch := range []string{"amd64", "arm64", "386"} {
		svc := &Service{OS: "windows", Arch: arch, Current: "1.2.3", Fetch: func(context.Context, string) (*http.Response, error) {
			t.Fatal("unsupported architecture or apply reached the network")
			return nil, fmt.Errorf("unexpected fetch")
		}}
		if arch == "386" {
			if r := svc.Check(t.Context(), false); r.Status != "unsupported" || strings.Contains(r.Message, "macOS") {
				t.Fatal(r)
			}
		}
		if err := svc.Apply(t.Context(), "1.2.4", []int{1}); err == nil || !strings.Contains(err.Error(), "Windows") || strings.Contains(err.Error(), "macOS") || svc.Progress().Stage != "idle" {
			t.Fatalf("Windows apply should refuse before changing installation state: %v %+v", err, svc.Progress())
		}
	}
}
