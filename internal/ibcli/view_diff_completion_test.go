package ibcli

import (
	"reflect"
	"testing"
	"time"
)

func TestDNSViewDiffCompletionUsesSharedCachedZonesAcrossThreeViews(t *testing.T) {
	app := testApp(t)
	profile := writeCompletionProfile(t, app, "https://infoblox.invalid")
	now := time.Now()
	for view, zones := range map[string][]map[string]any{
		"view-a": {{"fqdn": "Shared.Example.com."}, {"fqdn": "a-only.example.com"}},
		"view-b": {{"fqdn": "shared.example.com"}, {"fqdn": "other.example.com"}},
		"view-c": {{"fqdn": "shared.example.com"}, {"fqdn": "other.example.com"}},
	} {
		viewProfile := profile
		viewProfile.DNSView = view
		if err := app.writeCachedZones(viewProfile, zones, now); err != nil {
			t.Fatalf("write %s cache: %v", view, err)
		}
	}

	assertCompletions := func(args []string, input string, want []string) {
		t.Helper()
		got, _ := app.dnsViewDiffCompletion(nil, args, input)
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("completion(%v, %q) = %#v, want %#v", args, input, got, want)
		}
	}
	assertCompletions(nil, "shared", []string{"shared.example.com"})
	assertCompletions(nil, "", []string{"other.example.com", "shared.example.com"})
	assertCompletions([]string{"shared.example.com"}, "", []string{"view-a", "view-b", "view-c"})
	assertCompletions([]string{"shared.example.com", "view-a"}, "", []string{"view-b", "view-c"})
	assertCompletions([]string{"a-only.example.com"}, "", []string{})
}

func TestDNSViewDiffCompletionSingleViewHasNoSharedCandidates(t *testing.T) {
	app := testApp(t)
	profile := writeCompletionProfile(t, app, "https://infoblox.invalid")
	if err := app.writeCachedZones(profile, []map[string]any{{"fqdn": "only.example.com"}}, time.Now()); err != nil {
		t.Fatalf("write cache: %v", err)
	}
	got, _ := app.dnsViewDiffCompletion(nil, nil, "")
	if len(got) != 0 {
		t.Fatalf("single-view candidates = %#v, want none", got)
	}
}

func TestDNSViewDiffCompletionColdCachePrefetchAndFlagSkip(t *testing.T) {
	app := testApp(t)
	writeCompletionProfile(t, app, "https://infoblox.invalid")
	refreshes := make(chan string, 2)
	app.backgroundNetRefresher = func(_ Profile, kind string, _ string, _ string) error {
		refreshes <- kind
		return nil
	}

	got, _ := app.dnsViewDiffCompletion(nil, nil, "")
	if len(got) != 0 {
		t.Fatalf("cold-cache candidates = %#v, want none", got)
	}
	select {
	case kind := <-refreshes:
		if kind != dnsZoneCatalogCacheKind {
			t.Fatalf("cold-cache refresh kind = %q, want %q", kind, dnsZoneCatalogCacheKind)
		}
	case <-time.After(time.Second):
		t.Fatal("cold cache did not dispatch its detached refresh")
	}

	app.dnsViewDiffCompletion(nil, []string{"--profile"}, "")
	select {
	case kind := <-refreshes:
		t.Fatalf("flag completion dispatched refresh kind %q", kind)
	default:
	}
}

func TestDNSZoneCatalogClearedWithGlobalAndProfileCaches(t *testing.T) {
	for _, clear := range []struct {
		name string
		run  func(*App, Profile) error
	}{
		{name: "global", run: func(app *App, _ Profile) error { return app.clearCache() }},
		{name: "profile", run: func(app *App, profile Profile) error { return app.clearProfileCache(profile.Name) }},
	} {
		t.Run(clear.name, func(t *testing.T) {
			app := testApp(t)
			profile := writeCompletionProfile(t, app, "https://infoblox.invalid")
			if err := app.writeBadgerCacheEntry(
				cacheEntryKey(dnsZoneCatalogCacheKind, cacheProfileName(profile)),
				badgerCacheEntry{
					Kind:     dnsZoneCatalogCacheKind,
					Profile:  cacheProfileName(profile),
					CachedAt: time.Now().Unix(),
					Rows:     []map[string]any{{"name": "view-a"}},
				},
			); err != nil {
				t.Fatalf("write catalog: %v", err)
			}
			if err := clear.run(app, profile); err != nil {
				t.Fatalf("clear cache: %v", err)
			}
			if _, found, err := app.readProfileCacheEntry(profile, dnsZoneCatalogCacheKind); err != nil {
				t.Fatalf("read catalog after clear: %v", err)
			} else if found {
				t.Fatal("catalog marker remains after cache clear")
			}
		})
	}
}
