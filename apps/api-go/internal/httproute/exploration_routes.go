package httproute

import "net/http"

// ExplorationKey is the handler registration key for the 23 Exploration V2
// admin routes. Every rule below resolves to this single handler, which
// dispatches internally on method + path shape.
const ExplorationKey = "/api/admin/exploration"

// WithExploration appends the Exploration V2 REST + SSE route table. The routes
// are the locked contract in EXPLORATION-V2-ARCHITECTURE.md section 3 and are
// mirrored 1:1 by the merged console in apps/web.
//
// Served routes (prefix /api/admin/exploration):
//
//	GET    /missions
//	POST   /missions
//	GET    /missions/:id
//	PATCH  /missions/:id
//	DELETE /missions/:id
//	POST   /missions/:id/run
//	POST   /runs
//	GET    /runs
//	GET    /runs/:id
//	GET    /runs/:id/nodes
//	GET    /runs/:id/steps
//	GET    /runs/:id/stream
//	POST   /runs/:id/pause
//	POST   /runs/:id/resume
//	POST   /runs/:id/cancel
//	POST   /runs/:id/retry-failed
//	POST   /nodes/:id/deliver
//	GET    /blueprints
//	GET    /blueprints/:id
//	POST   /blueprints
//	PATCH  /blueprints/:id
//	POST   /blueprints/:id/versions/:version/approve
//	POST   /blueprints/:id/versions/:version/rollback
func WithExploration(rules []Rule) []Rule {
	base := ExplorationKey

	rules = appendExactKeyed(rules, ExplorationKey, base+"/missions", http.MethodGet, http.MethodPost)
	rules = appendSegmentRule(rules, ExplorationKey, base+"/missions/", true, false, "",
		http.MethodGet, http.MethodPatch, http.MethodDelete)
	rules = appendSegmentRule(rules, ExplorationKey, base+"/missions/", true, false, "/run", http.MethodPost)

	rules = appendExactKeyed(rules, ExplorationKey, base+"/runs", http.MethodGet, http.MethodPost)
	rules = appendSegmentRule(rules, ExplorationKey, base+"/runs/", true, false, "", http.MethodGet)
	rules = appendSegmentRule(rules, ExplorationKey, base+"/runs/", true, false, "/nodes", http.MethodGet)
	rules = appendSegmentRule(rules, ExplorationKey, base+"/runs/", true, false, "/steps", http.MethodGet)
	rules = appendSegmentRule(rules, ExplorationKey, base+"/runs/", true, false, "/stream", http.MethodGet)
	rules = appendSegmentRule(rules, ExplorationKey, base+"/runs/", true, false, "/pause", http.MethodPost)
	rules = appendSegmentRule(rules, ExplorationKey, base+"/runs/", true, false, "/resume", http.MethodPost)
	rules = appendSegmentRule(rules, ExplorationKey, base+"/runs/", true, false, "/cancel", http.MethodPost)
	rules = appendSegmentRule(rules, ExplorationKey, base+"/runs/", true, false, "/retry-failed", http.MethodPost)

	rules = appendSegmentRule(rules, ExplorationKey, base+"/nodes/", true, false, "/deliver", http.MethodPost)

	rules = appendExactKeyed(rules, ExplorationKey, base+"/blueprints", http.MethodGet, http.MethodPost)
	rules = appendSegmentRule(rules, ExplorationKey, base+"/blueprints/", true, false, "",
		http.MethodGet, http.MethodPatch)
	// /blueprints/:id/versions/:version/{approve,rollback} need two dynamic
	// segments plus a fixed tail action; express them with TailSegment.
	rules = append(rules,
		Rule{
			Prefix:      base + "/blueprints/",
			OneSegment:  true,
			Tail:        "/versions",
			TailSegment: true,
			TailSuffix:  "/approve",
			HandlerKey:  ExplorationKey,
			Methods:     map[string]bool{http.MethodPost: true, http.MethodOptions: true},
		},
		Rule{
			Prefix:      base + "/blueprints/",
			OneSegment:  true,
			Tail:        "/versions",
			TailSegment: true,
			TailSuffix:  "/rollback",
			HandlerKey:  ExplorationKey,
			Methods:     map[string]bool{http.MethodPost: true, http.MethodOptions: true},
		},
	)
	return rules
}
