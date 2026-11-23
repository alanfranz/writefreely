package writefreely

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

// newVersionServer starts a local stand-in for version.writefreely.org that
// always reports latest as the latest released version.
func newVersionServer(t *testing.T, latest string) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, latest)
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestUpdatesRoundTrip(t *testing.T) {
	const remoteLatest = "v0.16.0"
	srv := newVersionServer(t, remoteLatest)
	cache := newUpdatesCache(defaultUpdatesCacheTime, srv.URL)
	t.Run("New Updates Cache", func(t *testing.T) {

		if cache == nil {
			t.Fatal("Returned nil cache")
		}

		if cache.frequency != defaultUpdatesCacheTime {
			t.Fatalf("Got cache expiry frequency: %s but expected: %s", cache.frequency, defaultUpdatesCacheTime)
		}

		if cache.currentVersion != "v"+softwareVer {
			t.Fatalf("Got current version: %s but expected: %s", cache.currentVersion, "v"+softwareVer)
		}
	})

	t.Run("Release URL", func(t *testing.T) {
		// Don't use the cache's latest version here: it's fetched in the
		// background by newUpdatesCache, so it may not be there yet.
		for v, want := range map[string]string{
			"v0.17.2": "https://blog.writefreely.org/version-0-17-2",
			"v0.13.0": "https://blog.writefreely.org/version-0-13",
			"0.8.1":   "https://blog.writefreely.org/version-0-8-1",
		} {
			if got := wfReleaseNotesURL(v); got != want {
				t.Errorf("wfReleaseNotesURL(%q) = %q, want %q", v, got, want)
			}
		}
	})

	t.Run("Check Now", func(t *testing.T) {
		// Wait for the background check started by newUpdatesCache to finish:
		// it sets lastCheck while holding the lock for the whole check.
		deadline := time.Now().Add(5 * time.Second)
		cache.mu.Lock()
		for cache.lastCheck.IsZero() {
			cache.mu.Unlock()
			if time.Now().After(deadline) {
				t.Fatal("Background update check didn't run")
			}
			time.Sleep(10 * time.Millisecond)
			cache.mu.Lock()
		}

		prevLastCheck := cache.lastCheck

		// force to known older version for latest and current
		prevLatestVer := "v0.8.1"
		cache.latestVersion = prevLatestVer
		cache.currentVersion = "v0.8.0"
		cache.mu.Unlock()

		// ensure time between the background check and the next one
		time.Sleep(10 * time.Millisecond)

		err := cache.CheckNow()
		if err != nil {
			t.Fatalf("Error should be nil, got: %v", err)
		}

		if prevLastCheck == cache.lastCheck {
			t.Fatal("Expected lastCheck to update")
		}

		if cache.lastCheck.Before(prevLastCheck) {
			t.Fatal("Last check should be newer than previous")
		}

		if cache.latestVersion != remoteLatest {
			t.Fatalf("Expected latestVersion to update to %s, got %s", remoteLatest, cache.latestVersion)
		}

		if url, want := cache.ReleaseNotesURL(), "https://blog.writefreely.org/version-0-16"; url != want {
			t.Fatalf("Got release notes URL %s, want %s", url, want)
		}

	})

	t.Run("Are Available", func(t *testing.T) {
		if !cache.AreAvailable() {
			t.Fatalf("Cache reports not updates but Current is %s and Latest is %s", cache.currentVersion, cache.latestVersion)
		}
	})

	t.Run("Latest Version", func(t *testing.T) {
		gotLatest := cache.LatestVersion()
		if gotLatest != cache.latestVersion {
			t.Fatalf("Malformed latest version. Expected: %s but got: %s", cache.latestVersion, gotLatest)
		}
	})
}

func TestUpdatesCheckUnreachable(t *testing.T) {
	// Point at a server that's no longer listening.
	srv := httptest.NewServer(http.NotFoundHandler())
	srv.Close()

	cache := &updatesCache{
		frequency:      defaultUpdatesCacheTime,
		currentVersion: "v0.8.0",
		latestVersion:  "v0.8.1",
		versionURL:     srv.URL,
	}
	if err := cache.CheckNow(); err == nil {
		t.Fatal("Expected an error when the version server is unreachable")
	}
	if cache.checkError == nil {
		t.Error("Expected checkError to be recorded")
	}
	if cache.latestVersion != "v0.8.1" {
		t.Errorf("latestVersion changed to %s after a failed check", cache.latestVersion)
	}
}
