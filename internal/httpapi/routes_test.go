package httpapi

import "testing"

func TestV01AllNonGetRoutesDeclareRoles(t *testing.T) {
	for _, rt := range routeTable {
		if rt.method != "GET" && len(rt.roles) == 0 {
			t.Fatalf("route %s %s has no declared roles", rt.method, rt.pattern)
		}
	}
}
