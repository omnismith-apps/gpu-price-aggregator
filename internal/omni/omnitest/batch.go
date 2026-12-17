package omnitest

import (
	"encoding/json"
	"net/http"
	"strings"
)

// FailBatchKey makes the next batch upsert of key fail with status. A 422
// carries a field error on every attribute of the op. Any other status
// carries no field errors.
func (s *Server) FailBatchKey(key string, status int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.batchFail == nil {
		s.batchFail = map[string]int{}
	}
	s.batchFail[key] = status
}

// batch is POST /entities/batch for op "upsert" with atomic false: every op
// is applied on its own, and the answer has one result per op, in order.
func (s *Server) batch(w http.ResponseWriter, body []byte) {
	var req struct {
		Operations []struct {
			Op          string         `json:"op"`
			Template    *string        `json:"template"`
			ExternalKey *string        `json:"external_key"`
			Attributes  map[string]any `json:"attributes"`
		} `json:"operations"`
		Atomic *bool `json:"atomic"`
	}
	if err := json.Unmarshal(body, &req); err != nil || len(req.Operations) == 0 {
		problem(w, 400, "Bad Request", "operations are required", "")
		return
	}
	if len(req.Operations) > 100 {
		validation(w, map[string][]string{"operations": {"At most 100 operations."}})
		return
	}
	if req.Atomic == nil || *req.Atomic {
		problem(w, 400, "Bad Request", "omnitest supports atomic false only", "")
		return
	}
	results := make([]map[string]any, 0, len(req.Operations))
	created := 0
	updated := 0
	failed := 0
	for i, op := range req.Operations {
		res := map[string]any{"index": i, "op": op.Op}
		fail := func(status int, title string, errs map[string][]string) {
			e := map[string]any{"type": "error/" + strings.ToLower(strings.ReplaceAll(title, " ", "_")), "title": title, "status": status, "detail": title}
			if errs != nil {
				e["errors"] = errs
			}
			res["status"] = "failed"
			res["id"] = nil
			res["created"] = nil
			res["error"] = e
			failed++
		}
		switch {
		case op.Op != "upsert":
			fail(400, "Bad Request", nil)
		case op.Template == nil || op.ExternalKey == nil || strings.TrimSpace(*op.ExternalKey) == "":
			fail(422, "Validation Failed", map[string][]string{"external_key": {"Required for upsert."}})
		default:
			key := strings.TrimSpace(*op.ExternalKey)
			t := s.tplByRef(*op.Template)
			if t == nil {
				fail(422, "Validation Failed", map[string][]string{"template": {"Unknown template."}})
				break
			}
			if status, ok := s.batchFail[key]; ok {
				delete(s.batchFail, key)
				var errs map[string][]string
				title := "Injected"
				if status == http.StatusUnprocessableEntity {
					title = "Validation Failed"
					errs = map[string][]string{}
					for slug := range op.Attributes {
						errs["attributes."+slug] = []string{"Injected field error."}
					}
				}
				fail(status, title, errs)
				break
			}
			if errs := s.attributeErrors(t, op.Attributes); errs != nil {
				fail(422, "Validation Failed", errs)
				break
			}
			id, isNew := s.upsertLocked(t, key, op.Attributes)
			if isNew {
				created++
			} else {
				updated++
			}
			res["status"] = "succeeded"
			res["id"] = id
			res["created"] = isNew
		}
		if s.OmitBatchIndex {
			delete(res, "index")
		}
		results = append(results, res)
	}
	writeJSON(w, 200, map[string]any{
		"atomic": false, "total": len(req.Operations), "created": created, "updated": updated,
		"replaced": 0, "deleted": 0, "failed": failed, "results": results,
	})
}
