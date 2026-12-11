package selfupdate

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// serveRelease serves one archive and a checksums.txt that lists sum for it.
func serveRelease(t *testing.T, archive []byte, sum string) *Release {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("/r2backup_1.0.0_windows_amd64.zip", func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write(archive) })
	mux.HandleFunc("/checksums.txt", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, "%s  r2backup_1.0.0_windows_amd64.zip\n", sum)
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return &Release{
		Version:   "v1.0.0",
		Assets:    map[string]string{"windows_amd64": srv.URL + "/r2backup_1.0.0_windows_amd64.zip"},
		Checksums: srv.URL + "/checksums.txt",
	}
}

func TestDownloadArchiveVerifiesAndReportsProgress(t *testing.T) {
	archive := zipped(t, "r2bw.exe", []byte("launcher"))
	got := sha256.Sum256(archive)
	rel := serveRelease(t, archive, hex.EncodeToString(got[:]))

	var last int64
	data, _, err := DownloadArchive(context.Background(), rel, "windows_amd64", func(done, total int64) { last = done })
	if err != nil {
		t.Fatal(err)
	}
	if last != int64(len(archive)) {
		t.Fatalf("progress ended at %d, want %d", last, len(archive))
	}
	b, ok, err := ZipFile(data, "r2b.exe", "r2bw.exe")
	if err != nil || !ok || string(b) != "launcher" {
		t.Fatalf("ZipFile = %q, %v, %v", b, ok, err)
	}
	if _, ok, _ := ZipFile(data, "missing.exe"); ok {
		t.Fatal("found a file that is not there")
	}
}

func TestDownloadArchiveRefusesATamperedArchive(t *testing.T) {
	rel := serveRelease(t, zipped(t, "r2b.exe", []byte("evil")), strings.Repeat("0", 64))
	if _, _, err := DownloadArchive(context.Background(), rel, "windows_amd64", nil); err == nil || !strings.Contains(err.Error(), "checksum mismatch") {
		t.Fatalf("err = %v, want a checksum mismatch", err)
	}
}

func TestDownloadArchiveRefusesAReleaseWithoutChecksums(t *testing.T) {
	rel := &Release{Version: "v1.0.0", Assets: map[string]string{"windows_amd64": "http://127.0.0.1:1/x.zip"}}
	if _, _, err := DownloadArchive(context.Background(), rel, "windows_amd64", nil); err == nil {
		t.Fatal("installed something it could not check")
	}
}

// releaseFromSite lists a release on a fake site and serves its files from the
// site and, when gh is not nil, from a fake GitHub too. It returns the release
// Latest found and how many file downloads each answered.
func releaseFromSite(t *testing.T, archive []byte, ghUp bool) (rel *Release, siteHits, ghHits *int) {
	t.Helper()
	sum := sha256.Sum256(archive)
	files := func(hits *int) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			switch {
			case strings.HasSuffix(r.URL.Path, "/checksums.txt"):
				*hits++
				fmt.Fprintf(w, "%s  r2backup_9.9.9_windows_amd64.zip\n", hex.EncodeToString(sum[:]))
			case strings.HasSuffix(r.URL.Path, "/r2backup_9.9.9_windows_amd64.zip"):
				*hits++
				_, _ = w.Write(archive)
			default:
				http.NotFound(w, r)
			}
		}
	}
	siteHits, ghHits = new(int), new(int)
	var site *httptest.Server
	siteFiles := files(siteHits)
	site = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/release/latest.json" {
			fmt.Fprintf(w, listingJSON, site.URL)
			return
		}
		siteFiles(w, r)
	}))
	t.Cleanup(site.Close)
	ghFiles := files(ghHits)
	gh := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !ghUp || !strings.HasPrefix(r.URL.Path, "/someone/repo/releases/download/v9.9.9/") {
			http.Error(w, "blocked", http.StatusForbidden)
			return
		}
		ghFiles(w, r)
	}))
	t.Cleanup(gh.Close)

	restore, restoreSite, restoreDL := githubAPI, siteAPI, githubDownload
	githubAPI, siteAPI, githubDownload = gh.URL, site.URL, gh.URL
	t.Cleanup(func() { githubAPI, siteAPI, githubDownload = restore, restoreSite, restoreDL })

	rel, err := Latest(context.Background(), "someone/repo")
	if err != nil {
		t.Fatal(err)
	}
	return rel, siteHits, ghHits
}

// The site's downloads are slow from some places, so a release listed there
// is downloaded from GitHub when GitHub answers.
func TestDownloadPrefersGitHubForAReleaseListedOnTheSite(t *testing.T) {
	archive := zipped(t, "r2b.exe", []byte("new"))
	rel, siteHits, ghHits := releaseFromSite(t, archive, true)
	data, _, err := DownloadArchive(context.Background(), rel, "windows_amd64", nil)
	if err != nil || len(data) != len(archive) {
		t.Fatalf("DownloadArchive: %d bytes, %v", len(data), err)
	}
	if *ghHits != 2 || *siteHits != 0 {
		t.Fatalf("downloads: GitHub %d, site %d; want 2, 0", *ghHits, *siteHits)
	}
}

// A network that blocks GitHub still installs and updates, from the site.
func TestDownloadFallsBackToTheSiteWhenGitHubIsBlocked(t *testing.T) {
	archive := zipped(t, "r2b.exe", []byte("new"))
	rel, siteHits, ghHits := releaseFromSite(t, archive, false)
	data, _, err := DownloadArchive(context.Background(), rel, "windows_amd64", nil)
	if err != nil || len(data) != len(archive) {
		t.Fatalf("DownloadArchive: %d bytes, %v", len(data), err)
	}
	if *siteHits != 2 || *ghHits != 0 {
		t.Fatalf("downloads: site %d, GitHub %d; want 2, 0", *siteHits, *ghHits)
	}
}
