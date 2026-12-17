package omni

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"

	omnismithsdk "github.com/omnismith-sdk/go"
)

// EntityByKey returns the live record of the template
// holding key (spec 011 FR-011). Only the id is wanted, so the projection asks
// for the standard fields only.
func (c *Client) EntityByKey(ctx context.Context, templateSlug, key string) (string, bool, error) {
	res, resp, err := c.sdk.EntityAPI.GetEntityByKey(ctx, templateSlug).Key(key).Execute() //nolint:bodyclose // Execute drains and closes the body
	if id, ok := idDespiteDecodeError(resp, err); ok {
		return id, true, nil
	}
	if err != nil {
		err = mapErr("get entity by key", resp, err)
		if errors.Is(err, ErrNotFound) {
			return "", false, nil
		}
		return "", false, err
	}
	return res.GetId(), true, nil
}

// idDespiteDecodeError reads the id of a 2xx entity response the SDK could
// not decode. The oneOf decoder of SDK v1.0.18 and v1.0.20 for attribute_values rejects an
// empty object, which is what the API returns for a record with no values
// (see docs/reference/omnismith-api-notes.md).
func idDespiteDecodeError(resp *http.Response, err error) (string, bool) {
	var gen *omnismithsdk.GenericOpenAPIError
	if err == nil || resp == nil || resp.StatusCode/100 != 2 || !errors.As(err, &gen) {
		return "", false
	}
	var body struct {
		ID string `json:"id"`
	}
	if json.Unmarshal(gen.Body(), &body) != nil || body.ID == "" {
		return "", false
	}
	return body.ID, true
}

// UpsertByKey is one atomic create-or-update by key
// (spec 011 FR-011). A 409 is recognisable as ErrKeyTaken.
func (c *Client) UpsertByKey(ctx context.Context, templateSlug, key string, attrs map[string]any) (string, bool, error) {
	values, err := plainValues("upsert entity", attrs)
	if err != nil {
		return "", false, err
	}
	req := omnismithsdk.NewUpsertEntityByKeyRequest(key, values)
	res, resp, err := c.sdk.EntityAPI.UpsertEntityByKey(ctx, templateSlug).UpsertEntityByKeyRequest(*req).Execute() //nolint:bodyclose // Execute drains and closes the body
	if err != nil {
		return "", false, mapErr("upsert entity by key", resp, err)
	}
	return res.GetId(), res.GetCreated(), nil
}

// CreateEntity creates an entity without a key. Resolution no longer uses
// it; sandbox tests seed legacy host entities with it (spec 011 NFR-006).
func (c *Client) CreateEntity(ctx context.Context, templateSlug string, attrs map[string]any) (string, error) {
	values, err := plainValues("create entity", attrs)
	if err != nil {
		return "", err
	}
	req := omnismithsdk.NewCreateEntityRequest(values)
	res, resp, err := c.sdk.EntityAPI.CreateEntity(ctx, templateSlug).CreateEntityRequest(*req).Execute() //nolint:bodyclose // Execute drains and closes the body
	if err != nil {
		return "", mapErr("create entity", resp, err)
	}
	return res.GetId(), nil
}

// plainValues renders attribute values as the SDK's scalar union: strings,
// numbers or booleans according to their Go type.
func plainValues(op string, attrs map[string]any) (map[string]omnismithsdk.EntityAttributesInputValue, error) {
	values := make(map[string]omnismithsdk.EntityAttributesInputValue, len(attrs))
	for slug, v := range attrs {
		var in omnismithsdk.EntityAttributesInputValue
		switch x := v.(type) {
		case string:
			in.String = &x
		case bool:
			in.Bool = &x
		case float64:
			in.Float64 = &x
		case int:
			f := float64(x)
			in.Float64 = &f
		default:
			return nil, fmt.Errorf("%s: unsupported value type %T for %s", op, v, slug)
		}
		values[slug] = in
	}
	return values, nil
}

// KeyedEntity is the id and the external key of one record, with the stored
// ids of the list and reference attributes that the search asked for.
type KeyedEntity struct {
	ID, Key string
	// Links maps an attribute slug to a list item id or a referenced entity id.
	Links map[string]string
}

const (
	// searchPage is the number of records in one search request: the API maximum.
	searchPage = 100
	// maxSearchPages stops a search that does not end.
	maxSearchPages = 2000
)

// RecordsWhereTrue returns each record of the template whose boolean
// attribute boolSlug is true, with the stored ids of the list and reference
// attributes links. It reads the pages in id order until a page is not full.
// A record without a key is not returned. The search index can lag the most
// recent writes.
func (c *Client) RecordsWhereTrue(ctx context.Context, templateSlug, boolSlug string, links ...string) ([]KeyedEntity, error) {
	filter := omnismithsdk.NewEntityFilter(boolSlug, "eq")
	filter.SetValue(omnismithsdk.StringAsEntityFilterValue(omnismithsdk.PtrString("true")))
	req := omnismithsdk.NewSearchEntitiesRequest()
	req.SetFilterGroups([][]omnismithsdk.EntityFilter{{*filter}})
	req.SetFields(append([]string{boolSlug}, links...))
	var out []KeyedEntity
	for page := range maxSearchPages {
		res, resp, err := c.sdk.EntityAPI.SearchEntities(ctx, templateSlug).SearchEntitiesRequest(*req).
			SortField("id").SortDirection("asc").Limit(searchPage).Offset(int32(page * searchPage)).Execute() //nolint:bodyclose // Execute drains and closes the body
		if err != nil {
			return nil, mapErr("search entities", resp, err)
		}
		data := res.GetData()
		for _, e := range data {
			k := e.GetExternalKey()
			if k == "" {
				continue
			}
			ke := KeyedEntity{ID: e.GetId(), Key: k, Links: map[string]string{}}
			for _, slug := range links {
				if id := e.GetReferenceEntityIds()[slug]; id != "" {
					ke.Links[slug] = id
				} else if id := e.GetListItemIds()[slug]; id != "" {
					ke.Links[slug] = id
				}
			}
			out = append(out, ke)
		}
		if len(data) < searchPage {
			return out, nil
		}
	}
	return nil, fmt.Errorf("search entities: more than %d records", maxSearchPages*searchPage)
}
