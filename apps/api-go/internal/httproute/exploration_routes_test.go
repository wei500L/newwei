package httproute

import (
	"net/http"
	"testing"
)

func TestExplorationRoutesMatchMethodAndShape(t *testing.T) {
	rules := BaseRules()
	rules = WithExploration(rules)
	gateway := New(rules)

	cases := []struct {
		method string
		path   string
	}{
		{http.MethodGet, "/api/admin/exploration/missions"},
		{http.MethodPost, "/api/admin/exploration/missions"},
		{http.MethodGet, "/api/admin/exploration/missions/m-1"},
		{http.MethodPatch, "/api/admin/exploration/missions/m-1"},
		{http.MethodDelete, "/api/admin/exploration/missions/m-1"},
		{http.MethodPost, "/api/admin/exploration/missions/m-1/run"},
		{http.MethodPost, "/api/admin/exploration/runs"},
		{http.MethodGet, "/api/admin/exploration/runs"},
		{http.MethodGet, "/api/admin/exploration/runs/r-1"},
		{http.MethodGet, "/api/admin/exploration/runs/r-1/nodes"},
		{http.MethodGet, "/api/admin/exploration/runs/r-1/steps"},
		{http.MethodGet, "/api/admin/exploration/runs/r-1/stream"},
		{http.MethodPost, "/api/admin/exploration/runs/r-1/pause"},
		{http.MethodPost, "/api/admin/exploration/runs/r-1/resume"},
		{http.MethodPost, "/api/admin/exploration/runs/r-1/cancel"},
		{http.MethodPost, "/api/admin/exploration/runs/r-1/retry-failed"},
		{http.MethodPost, "/api/admin/exploration/nodes/n-1/deliver"},
		{http.MethodGet, "/api/admin/exploration/blueprints"},
		{http.MethodPost, "/api/admin/exploration/blueprints"},
		{http.MethodGet, "/api/admin/exploration/blueprints/b-1"},
		{http.MethodPatch, "/api/admin/exploration/blueprints/b-1"},
		{http.MethodPost, "/api/admin/exploration/blueprints/b-1/versions/2/approve"},
		{http.MethodPost, "/api/admin/exploration/blueprints/b-1/versions/2/rollback"},
	}
	for _, tc := range cases {
		got := gateway.match(tc.method, tc.path)
		if got.Prefix == "" {
			t.Fatalf("%s %s matched no rule", tc.method, tc.path)
		}
		key := got.Prefix
		if got.HandlerKey != "" {
			key = got.HandlerKey
		}
		if key != ExplorationKey {
			t.Fatalf("%s %s key=%s, want %s", tc.method, tc.path, key, ExplorationKey)
		}
	}

	// A method the route table does not declare must not match.
	for _, tc := range []struct {
		method string
		path   string
	}{
		{http.MethodPut, "/api/admin/exploration/missions"},
		{http.MethodDelete, "/api/admin/exploration/runs/r-1"},
		{http.MethodPost, "/api/admin/exploration/nodes/n-1"},
		{http.MethodPost, "/api/admin/exploration/blueprints/b-1/versions/2/archive"},
	} {
		if got := gateway.match(tc.method, tc.path); got.Prefix != "" {
			t.Fatalf("%s %s unexpectedly matched %s", tc.method, tc.path, got.Prefix)
		}
	}
}
