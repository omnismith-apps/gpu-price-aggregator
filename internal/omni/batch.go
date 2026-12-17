package omni

import (
	"context"
	"errors"
	"fmt"

	omnismithsdk "github.com/omnismith-sdk/go"
)

// MaxBatch is the largest number of operations in one batch request.
const MaxBatch = 100

// Upsert is one create-or-update by external key in a batch.
type Upsert struct {
	Template string
	Key      string
	Attrs    map[string]any
}

// UpsertResult is the outcome of one Upsert. Err is set when the platform
// refused this operation. The other operations of the batch are not affected.
type UpsertResult struct {
	Key     string
	ID      string
	Created bool
	Err     error
}

// errNoResult is the error of an operation that the batch answer did not report.
var errNoResult = errors.New("the batch answer has no result for this operation")

// BatchUpsert sends at most MaxBatch upserts in one non-atomic batch request.
// It returns one result per input, in input order. The call returns an error
// only when the request as a whole failed. A refused operation has its error
// in its result.
func (c *Client) BatchUpsert(ctx context.Context, ops []Upsert) ([]UpsertResult, error) {
	if len(ops) == 0 {
		return nil, nil
	}
	if len(ops) > MaxBatch {
		return nil, fmt.Errorf("batch upsert: %d operations, at most %d allowed", len(ops), MaxBatch)
	}
	inputs := make([]omnismithsdk.BatchOperationInput, 0, len(ops))
	for _, op := range ops {
		values, err := plainValues("batch upsert "+op.Key, op.Attrs)
		if err != nil {
			return nil, err
		}
		in := omnismithsdk.NewBatchOperationInput("upsert")
		in.SetTemplate(op.Template)
		in.SetExternalKey(op.Key)
		in.SetAttributes(values)
		inputs = append(inputs, *in)
	}
	req := omnismithsdk.NewBatchWriteEntitiesRequest(inputs)
	req.SetAtomic(false)
	res, resp, err := c.sdk.EntityAPI.BatchWriteEntities(ctx).BatchWriteEntitiesRequest(*req).Execute() //nolint:bodyclose // Execute drains and closes the body
	if err != nil {
		return nil, mapErr("batch upsert", resp, err)
	}
	out := make([]UpsertResult, len(ops))
	for i, op := range ops {
		out[i] = UpsertResult{Key: op.Key, Err: fmt.Errorf("batch upsert %s: %w", op.Key, errNoResult)}
	}
	for pos, r := range res.GetResults() {
		// The index is optional. Without it, the results are in input order.
		i := pos
		if idx, ok := r.GetIndexOk(); ok && idx != nil {
			i = int(*idx)
		}
		if i < 0 || i >= len(ops) {
			continue
		}
		if e, ok := r.GetErrorOk(); ok && e != nil {
			out[i].Err = fmt.Errorf("batch upsert %s: %w", ops[i].Key, apiErrorOf(e))
			continue
		}
		out[i].ID = r.GetId()
		out[i].Created = r.GetCreated()
		out[i].Err = nil
		if out[i].ID == "" {
			out[i].Err = fmt.Errorf("batch upsert %s: the result has no id (status %q)", ops[i].Key, r.GetStatus())
		}
	}
	return out, nil
}

// apiErrorOf converts the error of one batch operation into an *APIError.
func apiErrorOf(e *omnismithsdk.ErrorResponse) *APIError {
	ae := &APIError{Status: int(e.GetStatus()), Title: e.GetTitle(), Detail: e.GetDetail(), Code: e.GetCode()}
	raw, ok := e.AdditionalProperties["errors"].(map[string]any)
	if !ok {
		return ae
	}
	ae.Fields = map[string][]string{}
	for field, msgs := range raw {
		list, _ := msgs.([]any)
		for _, m := range list {
			if s, ok := m.(string); ok {
				ae.Fields[field] = append(ae.Fields[field], s)
			}
		}
	}
	return ae
}
