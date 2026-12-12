package apispec

import (
	"bytes"
	"cmp"
	"encoding/json"
	"fmt"
	"maps"
	"reflect"
	"slices"

	"github.com/swaggest/jsonschema-go"
	"github.com/swaggest/openapi-go"
	"github.com/swaggest/openapi-go/openapi31"
	"go.yaml.in/yaml/v3"
)

// SchemeBearer names the bearer token security scheme in the document.
const SchemeBearer = "bearerAuth"

// DocInfo is the document-level text.
type DocInfo struct {
	Title       string
	Version     string
	Description string
	Servers     []string
}

// Document builds the OpenAPI 3.1 document. The output is the same for
// every build: nothing in it comes from build metadata.
func (s Spec) Document(info DocInfo) (*openapi31.Spec, error) {
	r := openapi31.NewReflector()
	r.JSONSchemaReflector().DefaultOptions = append(r.JSONSchemaReflector().DefaultOptions,
		// Schema names are the Go type names, without the package prefix.
		jsonschema.InterceptDefName(func(t reflect.Type, _ string) string { return t.Name() }),
		jsonschema.InterceptNullability(omittedNotNull),
		// A nullable field of a named type is written anyOf [null, $ref];
		// normalize folds it into the inlined type where it can.
		func(rc *jsonschema.ReflectContext) { rc.EnvelopNullability = true },
	)
	doc := r.SpecEns()
	doc.Info.WithTitle(info.Title).WithVersion(info.Version)
	if info.Description != "" {
		doc.Info.WithDescription(info.Description)
	}
	for _, url := range info.Servers {
		doc.Servers = append(doc.Servers, openapi31.Server{URL: url})
	}

	doc.ComponentsEns().WithSecuritySchemes(map[string]openapi31.SecuritySchemeOrReference{
		SchemeBearer: {SecurityScheme: &openapi31.SecurityScheme{
			Description: ptr("The access token from the sign-in provider, as Authorization: Bearer <token>. Operations without it work anonymously."),
			HTTPBearer:  &openapi31.SecuritySchemeHTTPBearer{Scheme: "bearer", BearerFormat: ptr("JWT")},
		}},
	})

	ops := slices.Clone(s.Ops)
	slices.SortFunc(ops, func(a, b Op) int {
		return cmp.Or(cmp.Compare(a.Path, b.Path), cmp.Compare(a.Method, b.Method))
	})
	for _, op := range ops {
		if err := addOperation(r, op); err != nil {
			return nil, err
		}
	}
	return doc, nil
}

func addOperation(r *openapi31.Reflector, op Op) error {
	oc, err := r.NewOperationContext(op.Method, op.Path)
	if err != nil {
		return fmt.Errorf("apispec: %s: %w", op.ID, err)
	}
	oc.SetID(op.ID)
	oc.SetSummary(op.Summary)
	if op.Description != "" {
		oc.SetDescription(op.Description)
	}
	if op.Tag != "" {
		oc.SetTags(op.Tag)
	}
	for _, req := range op.request {
		oc.AddReqStructure(req)
	}
	if op.body != nil {
		oc.AddReqStructure(op.body, requiredBody)
	}
	if op.Bearer {
		oc.AddSecurity(SchemeBearer)
		if op.Anonymous {
			o, ok := oc.(openapi31.OperationExposer)
			if !ok {
				return fmt.Errorf("apispec: %s: operation is not exposed", op.ID)
			}
			// An empty requirement: no token is also accepted.
			o.Operation().Security = append([]map[string][]string{{}}, o.Operation().Security...)
		}
	}
	success := []openapi.ContentOption{openapi.WithHTTPStatus(op.success.Status)}
	if op.Returns != "" {
		success = append(success, withDescription(op.Returns))
	}
	if op.success.ContentType != "" {
		success = append(success, openapi.WithContentType(op.success.ContentType))
	}
	oc.AddRespStructure(op.success.Body, success...)
	for _, resp := range op.Responses {
		oc.AddRespStructure(resp.Body, responseOptions(resp)...)
	}
	return r.AddOperation(oc)
}

// responseOptions are a documented response's status, text, and media type.
func responseOptions(resp Response) []openapi.ContentOption {
	opts := []openapi.ContentOption{openapi.WithHTTPStatus(resp.Status)}
	if resp.Description != "" {
		opts = append(opts, withDescription(resp.Description))
	}
	if resp.ContentType != "" {
		opts = append(opts, openapi.WithContentType(resp.ContentType))
	}
	return opts
}

// YAML renders the document, normalized (normalize).
func (s Spec) YAML(info DocInfo) ([]byte, error) {
	doc, err := s.Document(info)
	if err != nil {
		return nil, err
	}
	raw, err := doc.MarshalJSON()
	if err != nil {
		return nil, err
	}
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		return nil, err
	}
	normalize(m)
	// The top level in reading order; everything below it sorted.
	var top yaml.Node
	top.Kind = yaml.MappingNode
	keys := slices.SortedFunc(maps.Keys(m), func(a, b string) int {
		return cmp.Or(cmp.Compare(topRank(a), topRank(b)), cmp.Compare(a, b))
	})
	for _, k := range keys {
		var v yaml.Node
		if err := v.Encode(m[k]); err != nil {
			return nil, err
		}
		top.Content = append(top.Content, &yaml.Node{Kind: yaml.ScalarNode, Value: k}, &v)
	}
	var buf bytes.Buffer
	enc := yaml.NewEncoder(&buf)
	enc.SetIndent(2)
	if err := enc.Encode(&top); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// topRank orders a document's top-level keys; unknown ones go last.
func topRank(key string) int {
	if i := slices.Index([]string{"openapi", "info", "servers", "security", "tags", "paths", "webhooks", "components"}, key); i >= 0 {
		return i
	}
	return 100
}

func withDescription(d string) openapi.ContentOption {
	return func(cu *openapi.ContentUnit) { cu.Description = d }
}

// omittedNotNull keeps a pointer field with omitempty from being nullable:
// the API leaves it out when unset and never sends null. A nullable:"true"
// tag (NullAdded) keeps null.
func omittedNotNull(p jsonschema.InterceptNullabilityParams) {
	if p.OmitEmpty && !p.NullAdded && p.Schema.HasType(jsonschema.Null) && p.Type.Kind() == reflect.Pointer {
		p.Schema.RemoveType(jsonschema.Null)
	}
}

// requiredBody marks the request body required: the decoder refuses a
// request without one.
func requiredBody(cu *openapi.ContentUnit) {
	cu.Customize = func(cor openapi.ContentOrReference) {
		if body, ok := cor.(*openapi31.RequestBodyOrReference); ok && body.RequestBody != nil {
			body.RequestBody.Required = ptr(true)
		}
	}
}

func ptr[T any](v T) *T { return &v }
