package ibcli

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"
)

func TestDNSEnsureCreatesForwardRecordAndIsIdempotent(t *testing.T) {
	var primaryRequests []string
	var recordExists bool
	var postPayload map[string]any
	primary := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		object := trimWAPIPath(r.URL.Path)
		primaryRequests = append(primaryRequests, r.Method+" "+object)
		if r.Method == http.MethodGet && object == "record:a" {
			if r.URL.Query().Get("view") != "default" || r.URL.Query().Get("zone") != "example.com" {
				t.Fatalf("A lookup query = %s, want view and zone scoped", r.URL.RawQuery)
			}
			result := []map[string]any{}
			if recordExists {
				result = append(result, map[string]any{
					"_ref":     "record:a/app-ref",
					"name":     "app.example.com",
					"ipv4addr": "192.0.2.10",
					"view":     "default",
					"zone":     "example.com",
					"ttl":      300,
					"use_ttl":  true,
				})
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"result": result})
			return
		}
		if r.Method == http.MethodPost && object == "record:a" {
			if err := json.NewDecoder(r.Body).Decode(&postPayload); err != nil {
				t.Fatalf("decode A payload: %v", err)
			}
			recordExists = true
			_ = json.NewEncoder(w).Encode("record:a/app-ref")
			return
		}
		t.Fatalf("unexpected primary request: %s %s", r.Method, object)
	}))
	defer primary.Close()

	read := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Fatalf("ensure lookup must use primary, got read-server request %s %s", r.Method, r.URL.Path)
	}))
	defer read.Close()

	app, stdout := dnsWorkflowApp(t, primary.URL, read.URL)
	args := []string{"--output", "json", "dns", "ensure", "a", "app", "192.0.2.10", "--ttl", "300", "--noptr"}
	if err := app.Execute(args); err != nil {
		t.Fatalf("first ensure: %v", err)
	}
	if err := app.Execute(args); err != nil {
		t.Fatalf("second ensure: %v", err)
	}

	for key, want := range map[string]any{
		"name":     "app.example.com",
		"ipv4addr": "192.0.2.10",
		"view":     "default",
		"ttl":      float64(300),
		"use_ttl":  true,
	} {
		if got := postPayload[key]; got != want {
			t.Errorf("POST payload[%s] = %#v, want %#v; payload = %#v", key, got, want, postPayload)
		}
	}
	if _, ok := postPayload["comment"]; ok {
		t.Errorf("POST payload unexpectedly includes empty comment: %#v", postPayload)
	}
	if got, want := strings.Join(primaryRequests, ","), "GET record:a,POST record:a,GET record:a"; got != want {
		t.Fatalf("primary requests = %q, want %q", got, want)
	}

	var outputs []map[string]any
	decoder := json.NewDecoder(strings.NewReader(stdout.String()))
	for {
		var output map[string]any
		if err := decoder.Decode(&output); err != nil {
			if err == io.EOF {
				break
			}
			t.Fatalf("decode ensure output: %v; stdout=%s", err, stdout.String())
		}
		outputs = append(outputs, output)
	}
	if len(outputs) != 2 {
		t.Fatalf("ensure outputs = %#v, want two JSON results; stdout=%s", outputs, stdout.String())
	}
	if outputs[0]["status"] != "created" || outputs[0]["changed"] != true || outputs[0]["forward"] != "created" {
		t.Errorf("first result = %#v, want created forward result", outputs[0])
	}
	if outputs[1]["status"] != "unchanged" || outputs[1]["changed"] != false || outputs[1]["forward"] != "unchanged" {
		t.Errorf("second result = %#v, want unchanged forward result", outputs[1])
	}
}

func TestDNSEnsureExplicitEmptyCommentClearsExistingComment(t *testing.T) {
	var putPayload map[string]any
	var primaryRequests []string
	primary := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		object := trimWAPIPath(r.URL.Path)
		primaryRequests = append(primaryRequests, r.Method+" "+object)
		switch {
		case r.Method == http.MethodGet && object == "record:a":
			_ = json.NewEncoder(w).Encode(map[string]any{"result": []map[string]any{{
				"_ref": "record:a/app-ref", "name": "app.example.com", "ipv4addr": "192.0.2.10",
				"view": "default", "zone": "example.com", "comment": "old comment",
			}}})
		case r.Method == http.MethodPut && object == "record:a/app-ref":
			if err := json.NewDecoder(r.Body).Decode(&putPayload); err != nil {
				t.Fatalf("decode A payload: %v", err)
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"_ref": "record:a/app-ref"})
		default:
			t.Fatalf("unexpected primary request: %s %s", r.Method, object)
		}
	}))
	defer primary.Close()
	read := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Fatalf("ensure lookup must use primary, got read-server request %s %s", r.Method, r.URL.Path)
	}))
	defer read.Close()

	app, stdout := dnsWorkflowApp(t, primary.URL, read.URL)
	if err := app.Execute([]string{"--output", "json", "dns", "ensure", "a", "app", "192.0.2.10", "--comment", "", "--noptr"}); err != nil {
		t.Fatalf("ensure with explicit empty comment: %v", err)
	}
	if got, want := strings.Join(primaryRequests, ","), "GET record:a,PUT record:a/app-ref"; got != want {
		t.Fatalf("primary requests = %q, want %q", got, want)
	}
	if value, ok := putPayload["comment"]; !ok || value != "" {
		t.Errorf("PUT comment = %#v (present=%v), want explicit empty string", value, ok)
	}
	var output map[string]any
	if err := json.NewDecoder(strings.NewReader(stdout.String())).Decode(&output); err != nil {
		t.Fatalf("decode ensure output %q: %v", stdout.String(), err)
	}
	if output["forward"] != "updated" || output["changed"] != true {
		t.Errorf("ensure result = %#v, want updated forward", output)
	}
}

func TestDNSEnsureMatchingForwardWithUnrelatedPTRFailsBeforeWrites(t *testing.T) {
	var primaryRequests []string
	const reverseZone = "2.0.192.in-addr.arpa"
	primary := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		object := trimWAPIPath(r.URL.Path)
		primaryRequests = append(primaryRequests, r.Method+" "+object)
		switch {
		case r.Method == http.MethodGet && object == "record:a":
			if r.URL.Query().Get("view") != "default" || r.URL.Query().Get("zone") != "example.com" {
				t.Fatalf("A lookup query = %s, want view and zone scoped", r.URL.RawQuery)
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"result": []map[string]any{{
				"_ref":     "record:a/app-ref",
				"name":     "app.example.com",
				"ipv4addr": "192.0.2.10",
				"view":     "default",
				"zone":     "example.com",
			}}})
		case r.Method == http.MethodGet && object == zoneObject:
			_ = json.NewEncoder(w).Encode(map[string]any{"result": []map[string]any{{
				"fqdn": reverseZone, "view": "default", "zone_format": "IPV4",
			}}})
		case r.Method == http.MethodGet && object == "record:ptr":
			_ = json.NewEncoder(w).Encode(map[string]any{"result": []map[string]any{{
				"_ref":     "record:ptr/app-ref",
				"ipv4addr": "192.0.2.10",
				"ptrdname": "old.example.com",
				"zone":     reverseZone,
				"view":     "default",
			}}})
		default:
			t.Fatalf("ensure must reject unrelated PTR before writes; got %s %s", r.Method, object)
		}
	}))
	defer primary.Close()

	read := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Fatalf("ensure lookup must use primary, got read-server request %s %s", r.Method, r.URL.Path)
	}))
	defer read.Close()

	app, stdout := dnsWorkflowApp(t, primary.URL, read.URL)
	err := app.Execute([]string{"--output", "json", "dns", "ensure", "a", "app", "192.0.2.10"})
	if err == nil || !strings.Contains(err.Error(), "PTR conflict") {
		t.Fatalf("ensure error = %v, want unrelated PTR conflict", err)
	}
	if got, want := strings.Join(primaryRequests, ","), "GET record:a,GET zone_auth,GET record:ptr"; got != want {
		t.Fatalf("primary requests = %q, want %q", got, want)
	}
	if strings.Contains(strings.Join(primaryRequests, ","), "POST ") || strings.Contains(strings.Join(primaryRequests, ","), "PUT ") {
		t.Fatalf("conflicting PTR preflight attempted a write: %#v", primaryRequests)
	}
	if stdout.Len() != 0 {
		t.Errorf("failed preflight emitted success output: %s", stdout.String())
	}
}

func TestDNSEnsureMatchingForwardCreatesOnlyMissingPTR(t *testing.T) {
	var primaryRequests []string
	var ptrPayload map[string]any
	const reverseZone = "2.0.192.in-addr.arpa"
	primary := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		object := trimWAPIPath(r.URL.Path)
		primaryRequests = append(primaryRequests, r.Method+" "+object)
		switch {
		case r.Method == http.MethodGet && object == "record:a":
			_ = json.NewEncoder(w).Encode(map[string]any{"result": []map[string]any{{
				"_ref": "record:a/app-ref", "name": "app.example.com", "ipv4addr": "192.0.2.10",
				"view": "default", "zone": "example.com",
			}}})
		case r.Method == http.MethodGet && object == zoneObject:
			_ = json.NewEncoder(w).Encode(map[string]any{"result": []map[string]any{{
				"fqdn": reverseZone, "view": "default", "zone_format": "IPV4",
			}}})
		case r.Method == http.MethodGet && object == "record:ptr":
			_ = json.NewEncoder(w).Encode(map[string]any{"result": []map[string]any{}})
		case r.Method == http.MethodPost && object == "record:ptr":
			if err := json.NewDecoder(r.Body).Decode(&ptrPayload); err != nil {
				t.Fatalf("decode PTR payload: %v", err)
			}
			_ = json.NewEncoder(w).Encode("record:ptr/app-ref")
		default:
			t.Fatalf("unexpected primary request: %s %s", r.Method, object)
		}
	}))
	defer primary.Close()
	read := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Fatalf("ensure lookup must use primary, got read-server request %s %s", r.Method, r.URL.Path)
	}))
	defer read.Close()

	app, stdout := dnsWorkflowApp(t, primary.URL, read.URL)
	if err := app.Execute([]string{"--output", "json", "dns", "ensure", "a", "app", "192.0.2.10"}); err != nil {
		t.Fatalf("ensure with missing PTR: %v", err)
	}
	if got, want := strings.Join(primaryRequests, ","), "GET record:a,GET zone_auth,GET record:ptr,GET record:ptr,POST record:ptr"; got != want {
		t.Fatalf("primary requests = %q, want %q", got, want)
	}
	if ptrPayload["ptrdname"] != "app.example.com" || ptrPayload["ipv4addr"] != "192.0.2.10" {
		t.Errorf("PTR payload = %#v, want matching address and target", ptrPayload)
	}
	var output map[string]any
	if err := json.NewDecoder(strings.NewReader(stdout.String())).Decode(&output); err != nil {
		t.Fatalf("decode ensure output %q: %v", stdout.String(), err)
	}
	if output["status"] != "updated" || output["changed"] != true || output["forward"] != "unchanged" || output["ptr"] != "created" {
		t.Errorf("ensure result = %#v, want unchanged forward and created PTR", output)
	}
}

func TestDNSEnsureDirectPTRUpdatesIPv6Record(t *testing.T) {
	address := netip.MustParseAddr("2001:db8::10")
	reverseZone := reverseZoneCandidates(address)[0]
	var primaryRequests []string
	var putPayload map[string]any
	primary := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		object := trimWAPIPath(r.URL.Path)
		primaryRequests = append(primaryRequests, r.Method+" "+object)
		switch {
		case r.Method == http.MethodGet && object == zoneObject:
			rows := []map[string]any{}
			if r.URL.Query().Get("fqdn") == reverseZone {
				rows = append(rows, map[string]any{"fqdn": reverseZone, "view": "default", "zone_format": "IPV6"})
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"result": rows})
		case r.Method == http.MethodGet && object == "record:ptr":
			if r.URL.Query().Get("ipv6addr") != address.String() {
				t.Fatalf("PTR lookup query = %s, want ipv6addr %s", r.URL.RawQuery, address)
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"result": []map[string]any{{
				"_ref": "record:ptr/ipv6-ref", "ipv6addr": address.String(),
				"ptrdname": "old.example.com", "zone": reverseZone, "view": "default",
			}}})
		case r.Method == http.MethodPut && object == "record:ptr/ipv6-ref":
			if err := json.NewDecoder(r.Body).Decode(&putPayload); err != nil {
				t.Fatalf("decode PTR payload: %v", err)
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"_ref": "record:ptr/ipv6-ref"})
		default:
			t.Fatalf("unexpected primary request: %s %s", r.Method, object)
		}
	}))
	defer primary.Close()
	read := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Fatalf("direct PTR ensure must use primary, got read-server request %s %s", r.Method, r.URL.Path)
	}))
	defer read.Close()

	app, stdout := dnsWorkflowApp(t, primary.URL, read.URL)
	if err := app.Execute([]string{"--output", "json", "dns", "ensure", "ptr", address.String(), "ipv6.example.com"}); err != nil {
		t.Fatalf("ensure IPv6 PTR: %v", err)
	}
	if got, want := strings.Join(primaryRequests, ","), "GET zone_auth,GET record:ptr,PUT record:ptr/ipv6-ref"; got != want {
		t.Fatalf("primary requests = %q, want %q", got, want)
	}
	if putPayload["ptrdname"] != "ipv6.example.com" {
		t.Errorf("PTR payload = %#v, want updated target", putPayload)
	}
	if _, ok := putPayload["ipv4addr"]; ok {
		t.Errorf("PTR update payload unexpectedly contains ipv4addr: %#v", putPayload)
	}
	if _, ok := putPayload["ipv6addr"]; ok {
		t.Errorf("PTR update payload unexpectedly contains ipv6addr: %#v", putPayload)
	}
	var output map[string]any
	if err := json.NewDecoder(strings.NewReader(stdout.String())).Decode(&output); err != nil {
		t.Fatalf("decode ensure output %q: %v", stdout.String(), err)
	}
	if output["status"] != "updated" || output["changed"] != true || output["ptr"] != "updated" {
		t.Errorf("ensure result = %#v, want updated PTR", output)
	}
}

func TestDNSEnsureAddressChangePTRFailurePreservesOldPTRAndRetryDoesNotRepeatForwardWrite(t *testing.T) {
	const (
		oldAddress  = "192.0.2.10"
		newAddress  = "192.0.2.20"
		reverseZone = "2.0.192.in-addr.arpa"
	)
	currentAddress := oldAddress
	ptrPostCount := 0
	var primaryRequests []string
	primary := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		object := trimWAPIPath(r.URL.Path)
		primaryRequests = append(primaryRequests, r.Method+" "+object)
		switch {
		case r.Method == http.MethodGet && object == "record:a":
			_ = json.NewEncoder(w).Encode(map[string]any{"result": []map[string]any{{
				"_ref": "record:a/app-ref", "name": "app.example.com", "ipv4addr": currentAddress,
				"view": "default", "zone": "example.com",
			}}})
		case r.Method == http.MethodPut && object == "record:a/app-ref":
			var payload map[string]any
			if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
				t.Fatalf("decode forward payload: %v", err)
			}
			if payload["ipv4addr"] != newAddress {
				t.Fatalf("forward PUT payload = %#v, want address %s", payload, newAddress)
			}
			currentAddress = newAddress
			_ = json.NewEncoder(w).Encode(map[string]any{"_ref": "record:a/app-ref"})
		case r.Method == http.MethodGet && object == zoneObject:
			rows := []map[string]any{}
			if strings.HasSuffix(r.URL.Query().Get("fqdn"), ".in-addr.arpa") {
				rows = append(rows, map[string]any{
					"fqdn": reverseZone, "view": "default", "zone_format": "IPV4",
				})
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"result": rows})
		case r.Method == http.MethodGet && object == "record:ptr":
			_ = json.NewEncoder(w).Encode(map[string]any{"result": []map[string]any{}})
		case r.Method == http.MethodPost && object == "record:ptr":
			ptrPostCount++
			if ptrPostCount == 1 {
				w.WriteHeader(http.StatusForbidden)
				_ = json.NewEncoder(w).Encode(map[string]any{"Error": "PTR write forbidden"})
				return
			}
			_ = json.NewEncoder(w).Encode("record:ptr/new-ref")
		case r.Method == http.MethodDelete:
			t.Fatalf("ensure must preserve old PTR, unexpected DELETE %s", object)
		default:
			t.Fatalf("unexpected primary request: %s %s", r.Method, object)
		}
	}))
	defer primary.Close()
	read := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Fatalf("ensure lookup must use primary, got read-server request %s %s", r.Method, r.URL.Path)
	}))
	defer read.Close()

	app, stdout := dnsWorkflowApp(t, primary.URL, read.URL)
	args := []string{"--output", "json", "dns", "ensure", "a", "app", newAddress}
	err := app.Execute(args)
	if err == nil || !strings.Contains(err.Error(), "PTR write forbidden") {
		t.Fatalf("first ensure error = %v, want PTR write failure", err)
	}
	if currentAddress != newAddress {
		t.Fatalf("forward address after partial run = %q, want %s", currentAddress, newAddress)
	}
	firstOutput := map[string]any{}
	if err := json.NewDecoder(strings.NewReader(stdout.String())).Decode(&firstOutput); err != nil {
		t.Fatalf("decode partial ensure output %q: %v", stdout.String(), err)
	}
	if firstOutput["status"] != "partial" || firstOutput["changed"] != true ||
		firstOutput["forward"] != "updated" || firstOutput["ptr"] != "failed" ||
		firstOutput["old_address"] != oldAddress || firstOutput["old_ptr"] != "preserved" {
		t.Errorf("partial ensure result = %#v, want forward updated, PTR failed, old address preserved", firstOutput)
	}

	if err := app.Execute(args); err != nil {
		t.Fatalf("retry ensure: %v", err)
	}
	if got, want := ptrPostCount, 2; got != want {
		t.Fatalf("PTR POST count = %d, want initial failure plus one retry", got)
	}
	if got, want := strings.Join(primaryRequests, ","), "GET record:a,GET zone_auth,GET record:ptr,GET record:ptr,PUT record:a/app-ref,POST record:ptr,GET record:a,GET zone_auth,GET record:ptr,GET record:ptr,POST record:ptr"; got != want {
		t.Fatalf("primary requests = %q, want %q", got, want)
	}
	for _, request := range primaryRequests {
		if request == "DELETE record:ptr/old-ref" {
			t.Fatalf("old PTR was deleted: %#v", primaryRequests)
		}
	}
	var outputs []map[string]any
	decoder := json.NewDecoder(strings.NewReader(stdout.String()))
	for {
		var output map[string]any
		if err := decoder.Decode(&output); err != nil {
			if err == io.EOF {
				break
			}
			t.Fatalf("decode ensure output: %v; stdout=%s", err, stdout.String())
		}
		outputs = append(outputs, output)
	}
	if len(outputs) != 2 {
		t.Fatalf("ensure outputs = %#v, want partial and retry results; stdout=%s", outputs, stdout.String())
	}
	if outputs[1]["status"] != "updated" || outputs[1]["changed"] != true ||
		outputs[1]["forward"] != "unchanged" || outputs[1]["ptr"] != "created" {
		t.Errorf("retry ensure result = %#v, want unchanged forward and created PTR", outputs[1])
	}
}
