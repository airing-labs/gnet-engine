package httpapi

import "testing"

func TestV01AllNonGetRoutesDeclareRoles(t *testing.T) {
	for _, rt := range routeTable {
		if rt.method != "GET" && len(rt.roles) == 0 {
			t.Fatalf("route %s %s has no declared roles", rt.method, rt.pattern)
		}
	}
}

// Tes 1/2: secret write routes are ADMIN-only; there is no read route.
func TestV02SecretRoutesAdminOnlyNoRead(t *testing.T) {
	want := map[string]bool{
		"/api/v1/routers/{id}/secret":       false,
		"/api/v1/olts/{id}/secret":          false,
		"/api/v1/acs/endpoints/{id}/secret": false,
	}
	for _, rt := range routeTable {
		if rt.pattern == "/api/v1/secrets" {
			t.Fatalf("GET secrets route must not exist: %s %s", rt.method, rt.pattern)
		}
		if _, ok := want[rt.pattern]; ok {
			if rt.method != "PUT" || len(rt.roles) != 1 || rt.roles[0] != "ADMIN" {
				t.Fatalf("route %s %s roles=%v want PUT ADMIN", rt.method, rt.pattern, rt.roles)
			}
			want[rt.pattern] = true
		}
	}
	for pattern, found := range want {
		if !found {
			t.Fatalf("missing secret route %s", pattern)
		}
	}
}
