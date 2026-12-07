package gravixlayer

import (
	"context"
	"net/http"
	"strings"
	"testing"
)

const testVerificationID = "a1b2c3d4-0000-4000-8000-000000000001"
const testRouteID = "a1b2c3d4-0000-4000-8000-000000000002"

func verificationJSON() map[string]any {
	return map[string]any{
		"id":     testVerificationID,
		"domain": "example.com",
		"state":  "pending",
		"verification": map[string]any{
			"type":  "txt",
			"name":  "_gravixlayer-verify.example.com",
			"value": "deadbeef0123456789abcdef01234567",
		},
		"created_at": "2026-12-07T00:00:00Z",
	}
}

func routeJSON() map[string]any {
	return map[string]any{
		"id":         testRouteID,
		"hostname":   "app.example.com",
		"state":      "attaching",
		"target":     map[string]any{"kind": "web_service", "runtime_id": "rt-1", "port": 8080},
		"region":     "us-central-1",
		"dns":        map[string]any{"type": "cname", "name": "app.example.com", "value": "customers.gravixlayer.app"},
		"created_at": "2026-12-07T00:00:00Z",
	}
}

func domainsMock(t *testing.T) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		path := r.URL.Path
		body := decodeBody(t, r)
		switch {
		case path == "/v1/domains" && r.Method == http.MethodPost:
			if body["domain"] != "example.com" {
				t.Errorf("create body=%v", body)
			}
			writeJSON(t, w, 201, verificationJSON())
		case path == "/v1/domains" && r.Method == http.MethodGet:
			writeJSON(t, w, 200, map[string]any{"domains": []any{verificationJSON()}})
		case path == "/v1/domains/"+testVerificationID && r.Method == http.MethodGet:
			writeJSON(t, w, 200, verificationJSON())
		case path == "/v1/domains/"+testVerificationID+"/verify" && r.Method == http.MethodPost:
			out := verificationJSON()
			out["completed"] = false
			out["records_seen"] = []any{"wrong-token"}
			out["check_error"] = false
			writeJSON(t, w, 200, out)
		case path == "/v1/domains/"+testVerificationID && r.Method == http.MethodDelete:
			writeJSON(t, w, 200, map[string]any{"deleted": true})
		case path == "/v1/domains/routes" && r.Method == http.MethodPost:
			if body["hostname"] != "app.example.com" {
				t.Errorf("attach hostname=%v", body["hostname"])
			}
			if body["runtime_id"] != "rt-1" || body["port"] != float64(8080) {
				t.Errorf("attach target body=%v", body)
			}
			if body["project_id"] != "proj-1" {
				t.Errorf("attach project body=%v", body)
			}
			writeJSON(t, w, 201, routeJSON())
		case path == "/v1/domains/routes" && r.Method == http.MethodGet:
			writeJSON(t, w, 200, map[string]any{"routes": []any{routeJSON()}})
		case path == "/v1/domains/routes/"+testRouteID && r.Method == http.MethodGet:
			writeJSON(t, w, 200, routeJSON())
		case path == "/v1/domains/routes/"+testRouteID && r.Method == http.MethodPatch:
			if body["agent_id"] != "agent-9" {
				t.Errorf("repoint body=%v", body)
			}
			writeJSON(t, w, 200, routeJSON())
		case path == "/v1/domains/routes/"+testRouteID && r.Method == http.MethodDelete:
			writeJSON(t, w, 200, map[string]any{"detached": true})
		case path == "/v1/domains/routes/"+testRouteID+"/refresh" && r.Method == http.MethodPost:
			writeJSON(t, w, 200, routeJSON())
		default:
			t.Errorf("unexpected %s %s", r.Method, path)
			writeJSON(t, w, 404, map[string]any{"error": "not found"})
		}
	}
}

func TestDomainsCreateListGet(t *testing.T) {
	client, done := testClient(t, domainsMock(t))
	defer done()
	ctx := context.Background()

	created, err := client.Domains.Create(ctx, "example.com")
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if created.ID != testVerificationID || created.Verification.Name != "_gravixlayer-verify.example.com" {
		t.Errorf("created=%+v", created)
	}
	if created.Verification.Value == "" {
		t.Error("challenge token must be presented verbatim — it is the DNS instruction")
	}

	list, err := client.Domains.List(ctx)
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(list) != 1 || list[0].Domain != "example.com" {
		t.Errorf("list=%+v", list)
	}

	got, err := client.Domains.Get(ctx, testVerificationID)
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if got.State != "pending" {
		t.Errorf("got state=%q", got.State)
	}
}

func TestDomainsVerifyCarriesCheckError(t *testing.T) {
	client, done := testClient(t, domainsMock(t))
	defer done()
	result, err := client.Domains.Verify(context.Background(), testVerificationID)
	if err != nil {
		t.Fatalf("Verify: %v", err)
	}
	if result.Completed {
		t.Error("fixture is incomplete")
	}
	if result.CheckError == nil {
		t.Fatal("check_error must parse as a non-nil pointer in the incomplete branch")
	}
	if *result.CheckError {
		t.Error("fixture is a clean miss — check_error must be false")
	}
	if len(result.RecordsSeen) != 1 || result.RecordsSeen[0] != "wrong-token" {
		t.Errorf("records_seen=%v", result.RecordsSeen)
	}
	// The verification fields are embedded flat — the wire shape is one object.
	if result.State != "pending" || result.ID != testVerificationID {
		t.Errorf("embedded verification fields missing: %+v", result.DomainVerification)
	}
}

func TestDomainsVerifyCompletedOmitsCheckError(t *testing.T) {
	server := func(w http.ResponseWriter, r *http.Request) {
		out := verificationJSON()
		out["completed"] = true
		out["state"] = "verified"
		writeJSON(t, w, 200, out)
	}
	client, done := testClient(t, server)
	defer done()
	result, err := client.Domains.Verify(context.Background(), testVerificationID)
	if err != nil {
		t.Fatalf("Verify: %v", err)
	}
	if !result.Completed {
		t.Error("must complete")
	}
	if result.CheckError != nil {
		t.Errorf("completed responses never carry check_error, got %v", *result.CheckError)
	}
}

func TestDomainsRoutesLifecycle(t *testing.T) {
	client, done := testClient(t, domainsMock(t))
	defer done()
	ctx := context.Background()

	route, err := client.Domains.Attach(ctx, "app.example.com",
		RouteTargetInput{RuntimeID: "rt-1", Port: 8080}, DomainWriteOptions{ProjectID: "proj-1"})
	if err != nil {
		t.Fatalf("Attach: %v", err)
	}
	if route.State != "attaching" || route.Dns.Value != "customers.gravixlayer.app" {
		t.Errorf("route=%+v", route)
	}
	if route.Target.Kind != "web_service" || route.Target.Port != 8080 {
		t.Errorf("target=%+v", route.Target)
	}

	routes, err := client.Domains.ListRoutes(ctx)
	if err != nil {
		t.Fatalf("ListRoutes: %v", err)
	}
	if len(routes) != 1 || routes[0].Hostname != "app.example.com" {
		t.Errorf("routes=%+v", routes)
	}

	got, err := client.Domains.GetRoute(ctx, testRouteID)
	if err != nil {
		t.Fatalf("GetRoute: %v", err)
	}
	if got.ID != testRouteID {
		t.Errorf("got=%+v", got)
	}

	rep, err := client.Domains.Repoint(ctx, testRouteID, RouteTargetInput{AgentID: "agent-9"}, DomainWriteOptions{})
	if err != nil {
		t.Fatalf("Repoint: %v", err)
	}
	if rep == nil {
		t.Error("repoint returns the route")
	}

	ref, err := client.Domains.Refresh(ctx, testRouteID)
	if err != nil {
		t.Fatalf("Refresh: %v", err)
	}
	if ref == nil {
		t.Error("refresh returns the route")
	}

	if err := client.Domains.Detach(ctx, testRouteID); err != nil {
		t.Fatalf("Detach: %v", err)
	}
}

func TestDomainsTargetValidation(t *testing.T) {
	client, done := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		t.Error("validation failure must never reach the wire")
		writeJSON(t, w, 500, map[string]any{})
	})
	defer done()
	ctx := context.Background()

	cases := []struct {
		name   string
		target RouteTargetInput
	}{
		{"both targets", RouteTargetInput{RuntimeID: "rt", Port: 8080, AgentID: "a"}},
		{"neither target", RouteTargetInput{}},
		{"runtime without port", RouteTargetInput{RuntimeID: "rt"}},
		{"port out of range", RouteTargetInput{RuntimeID: "rt", Port: 70000}},
		{"negative port", RouteTargetInput{RuntimeID: "rt", Port: -1}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := client.Domains.Attach(ctx, "app.example.com", tc.target, DomainWriteOptions{})
			if err == nil {
				t.Fatal("must refuse client-side")
			}
			if !strings.Contains(err.Error(), "target") && !strings.Contains(err.Error(), "port") {
				t.Errorf("error should name the problem: %v", err)
			}
			_, rerr := client.Domains.Repoint(ctx, testRouteID, tc.target, DomainWriteOptions{})
			if rerr == nil {
				t.Fatal("repoint must refuse client-side too")
			}
		})
	}
}

func TestDomainsEmptyArgumentValidation(t *testing.T) {
	client, done := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		t.Error("validation failure must never reach the wire")
		writeJSON(t, w, 500, map[string]any{})
	})
	defer done()
	ctx := context.Background()
	if _, err := client.Domains.Create(ctx, ""); err == nil {
		t.Error("empty domain")
	}
	if _, err := client.Domains.Get(ctx, ""); err == nil {
		t.Error("empty verification id")
	}
	if _, err := client.Domains.Verify(ctx, ""); err == nil {
		t.Error("empty verify id")
	}
	if err := client.Domains.Delete(ctx, ""); err == nil {
		t.Error("empty delete id")
	}
	if _, err := client.Domains.Attach(ctx, "", RouteTargetInput{AgentID: "a"}, DomainWriteOptions{}); err == nil {
		t.Error("empty hostname")
	}
	if _, err := client.Domains.GetRoute(ctx, ""); err == nil {
		t.Error("empty route id")
	}
	if err := client.Domains.Detach(ctx, ""); err == nil {
		t.Error("empty detach id")
	}
	if _, err := client.Domains.Refresh(ctx, ""); err == nil {
		t.Error("empty refresh id")
	}
}

func TestDomainsPortWithAgentIsRefused(t *testing.T) {
	// Port is a web-service signal in every SDK: carrying it alongside an
	// agent target is the both-targets violation, never silently dropped.
	_, err := RouteTargetInput{AgentID: "agent-9", Port: 8080}.body()
	if err == nil {
		t.Fatal("agent+port must be refused as the both-targets case")
	}
	_, err = RouteTargetInput{Port: 8080}.body()
	if err == nil {
		t.Fatal("port alone must be refused")
	}
}
