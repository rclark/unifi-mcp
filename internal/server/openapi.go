package server

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/pb33f/libopenapi"
	"github.com/pb33f/libopenapi/datamodel/high/base"
	v3 "github.com/pb33f/libopenapi/datamodel/high/v3"
)

// spec holds the operations of an OpenAPI document.
type spec struct {
	Version    string
	Operations map[string]*operation
}

// operation is one OpenAPI operation with its schemas converted to plain JSON Schema.
type operation struct {
	Method       string
	Path         string
	Summary      string
	Description  string
	Params       []param
	Body         map[string]any
	BodyType     string
	BodyRequired bool
}

func (o *operation) key() string { return o.Method + " " + o.Path }

// param is one path or query parameter of an operation.
type param struct {
	Name        string
	In          string
	Required    bool
	Description string
	Schema      map[string]any
}

// loadSpec parses an OpenAPI 3.1 document.
func loadSpec(version string, data []byte) (*spec, error) {
	doc, err := libopenapi.NewDocument(data)
	if err != nil {
		return nil, fmt.Errorf("parsing OpenAPI document: %w", err)
	}
	model, err := doc.BuildV3Model()
	if err != nil {
		return nil, fmt.Errorf("building OpenAPI model: %w", err)
	}
	c := &converter{components: model.Model.Components}
	s := &spec{Version: version, Operations: map[string]*operation{}}
	for path, item := range model.Model.Paths.PathItems.FromOldest() {
		for method, raw := range item.GetOperations().FromOldest() {
			op, err := c.operation(strings.ToUpper(method), path, raw, item.Parameters)
			if err != nil {
				return nil, fmt.Errorf("%s %s: %w", strings.ToUpper(method), path, err)
			}
			s.Operations[op.key()] = op
		}
	}
	return s, nil
}

func (c *converter) operation(method, path string, raw *v3.Operation, shared []*v3.Parameter) (*operation, error) {
	op := &operation{Method: method, Path: path, Summary: raw.Summary, Description: raw.Description}
	seen := map[string]bool{}
	for _, p := range slices.Concat(raw.Parameters, shared) {
		if seen[p.In+" "+p.Name] {
			continue
		}
		seen[p.In+" "+p.Name] = true
		schema, err := c.schema(p.Schema)
		if err != nil {
			return nil, fmt.Errorf("parameter %s: %w", p.Name, err)
		}
		op.Params = append(op.Params, param{Name: p.Name, In: p.In, Required: isTrue(p.Required), Description: p.Description, Schema: schema})
	}
	slices.SortStableFunc(op.Params, func(a, b param) int {
		return paramRank(a) - paramRank(b)
	})

	if rb := raw.RequestBody; rb != nil && rb.Content != nil {
		op.BodyRequired = isTrue(rb.Required)
		op.BodyType = "application/json"
		media, ok := rb.Content.Get(op.BodyType)
		if !ok {
			op.BodyType = slices.Sorted(rb.Content.KeysFromOldest())[0]
			media = rb.Content.GetOrZero(op.BodyType)
		}
		var err error
		if op.Body, err = c.schema(media.Schema); err != nil {
			return nil, fmt.Errorf("request body: %w", err)
		}
	}
	return op, nil
}

func paramRank(p param) int {
	if p.In == "path" {
		return 0
	}
	return 1
}

func isTrue(b *bool) bool { return b != nil && *b }

// converter turns OpenAPI schemas into self-contained JSON Schema.
type converter struct {
	components *v3.Components
}

const maxSchemaDepth = 64

var (
	schemaMaps   = []string{"properties", "patternProperties", "$defs", "dependentSchemas"}
	schemaLists  = []string{"allOf", "anyOf", "oneOf", "prefixItems"}
	schemaValues = []string{"items", "additionalProperties", "not", "contains", "if", "then", "else", "propertyNames", "unevaluatedProperties", "unevaluatedItems"}
	openAPIOnly  = []string{"discriminator", "example", "examples", "xml", "externalDocs"}
)

// schema converts a libopenapi schema to plain JSON Schema.
func (c *converter) schema(sp *base.SchemaProxy) (map[string]any, error) {
	if sp == nil {
		return nil, nil
	}
	m, err := inline(sp)
	if err != nil {
		return nil, err
	}
	return c.convert(m, nil, 0)
}

// component returns a components/schemas entry with its references inlined.
func (c *converter) component(ref string) (map[string]any, error) {
	name, ok := strings.CutPrefix(ref, "#/components/schemas/")
	if !ok {
		return nil, fmt.Errorf("unsupported reference %q", ref)
	}
	sp, ok := c.components.Schemas.Get(strings.NewReplacer("~1", "/", "~0", "~").Replace(name))
	if !ok {
		return nil, fmt.Errorf("unknown reference %q", ref)
	}
	return inline(sp)
}

// inline renders a schema as a JSON object with every reference resolved in place.
func inline(sp *base.SchemaProxy) (map[string]any, error) {
	s, err := sp.BuildSchema()
	if err != nil {
		return nil, err
	}
	data, err := s.MarshalJSONInline()
	if err != nil {
		return nil, err
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	var m map[string]any
	if err := dec.Decode(&m); err != nil {
		return nil, err
	}
	return m, nil
}

// convert turns an inlined OpenAPI schema into plain JSON Schema. hidden holds
// the discriminators already being expanded.
func (c *converter) convert(node any, hidden map[string]bool, depth int) (map[string]any, error) {
	if depth > maxSchemaDepth {
		return nil, errors.New("schema nests too deeply or refers to itself")
	}
	m, ok := node.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("schema is %T, not an object", node)
	}
	if ref, ok := m["$ref"]; ok {
		return nil, fmt.Errorf("unresolved reference %v", ref)
	}
	if d, ok := m["discriminator"].(map[string]any); ok {
		mapping, _ := d["mapping"].(map[string]any)
		if key := discriminatorKey(d); len(mapping) > 0 && !hidden[key] {
			return c.expand(m, d, mapping, key, hidden, depth)
		}
	}

	out := map[string]any{}
	for k, v := range m {
		var err error
		switch {
		case slices.Contains(openAPIOnly, k), strings.HasPrefix(k, "x-"):
			continue
		case slices.Contains(schemaMaps, k):
			sub, _ := v.(map[string]any)
			conv := make(map[string]any, len(sub))
			for pk, pv := range sub {
				if conv[pk], err = c.convert(pv, hidden, depth+1); err != nil {
					return nil, fmt.Errorf("%s: %w", pk, err)
				}
			}
			out[k] = conv
		case slices.Contains(schemaLists, k):
			list, _ := v.([]any)
			conv := make([]any, len(list))
			for i, item := range list {
				if conv[i], err = c.convert(item, hidden, depth+1); err != nil {
					return nil, err
				}
			}
			out[k] = conv
		case slices.Contains(schemaValues, k):
			if b, ok := v.(bool); ok {
				out[k] = b
			} else if out[k], err = c.convert(v, hidden, depth+1); err != nil {
				return nil, err
			}
		default:
			out[k] = v
		}
	}
	describeEnum(m, out)
	if _, ok := out["allOf"]; ok {
		out = mergeAllOf(out)
	}
	return out, nil
}

// discriminatorKey identifies a discriminator by its property and mapping.
func discriminatorKey(d map[string]any) string {
	key, _ := json.Marshal(d)
	return string(key)
}

// expand replaces a discriminated base schema with one oneOf variant per
// mapped schema. Discriminator values that map to the same schema share a variant.
func (c *converter) expand(m, d, mapping map[string]any, key string, hidden map[string]bool, depth int) (map[string]any, error) {
	prop, _ := d["propertyName"].(string)
	inner := maps.Clone(hidden)
	if inner == nil {
		inner = map[string]bool{}
	}
	inner[key] = true
	base, err := c.convert(m, inner, depth+1)
	if err != nil {
		return nil, err
	}

	values := map[string][]string{}
	var refs []string
	for _, value := range slices.Sorted(maps.Keys(mapping)) {
		ref, _ := mapping[value].(string)
		if _, seen := values[ref]; !seen {
			refs = append(refs, ref)
		}
		values[ref] = append(values[ref], value)
	}

	variants := make([]any, 0, len(refs))
	for _, ref := range refs {
		target, err := c.component(ref)
		if err != nil {
			return nil, err
		}
		v, err := c.convert(target, inner, depth+1)
		if err != nil {
			return nil, err
		}
		v = mergeObjects(base, v)
		props := maps.Clone(asMap(v["properties"]))
		if props == nil {
			props = map[string]any{}
		}
		if vals := values[ref]; len(vals) == 1 {
			props[prop] = map[string]any{"type": "string", "const": vals[0]}
		} else {
			props[prop] = map[string]any{"type": "string", "enum": vals}
		}
		v["properties"] = props
		v["required"] = union(v["required"], []any{prop})
		variants = append(variants, v)
	}
	out := map[string]any{"oneOf": variants}
	if desc, ok := m["description"]; ok {
		out["description"] = desc
	}
	return out, nil
}

// describeEnum folds x-enum-descriptions into the description.
func describeEnum(src, out map[string]any) {
	enum, _ := src["enum"].([]any)
	descs, _ := src["x-enum-descriptions"].([]any)
	if len(enum) == 0 || len(enum) != len(descs) {
		return
	}
	var b strings.Builder
	if d, _ := out["description"].(string); d != "" {
		b.WriteString(d)
	}
	for i, v := range enum {
		fmt.Fprintf(&b, "\n- %v: %v", v, descs[i])
	}
	out["description"] = strings.TrimSpace(b.String())
}

var annotations = []string{"description", "title", "deprecated", "readOnly", "writeOnly", "default"}

// mergeAllOf flattens allOf into a single object schema. Annotation-only parts
// override the annotations of the part they describe. Several parts with oneOf
// or anyOf leave allOf in place.
func mergeAllOf(m map[string]any) map[string]any {
	var notes, schemas []map[string]any
	for _, part := range asSlice(m["allOf"]) {
		pm := asMap(part)
		if len(pm) > 0 && !slices.ContainsFunc(slices.Collect(maps.Keys(pm)), func(k string) bool { return !slices.Contains(annotations, k) }) {
			notes = append(notes, pm)
		} else {
			schemas = append(schemas, pm)
		}
	}
	if len(schemas) == 1 {
		out := maps.Clone(schemas[0])
		for _, note := range notes {
			maps.Copy(out, note)
		}
		maps.Copy(out, without(m, "allOf"))
		return out
	}
	for _, pm := range schemas {
		if pm["oneOf"] != nil || pm["anyOf"] != nil {
			return m
		}
	}
	out := without(m, "allOf")
	for _, part := range asSlice(m["allOf"]) {
		out = mergeObjects(out, asMap(part))
	}
	return out
}

// mergeObjects combines two object schemas. b wins conflicts other than
// description and required. a keeps its description. required becomes the union of both.
func mergeObjects(a, b map[string]any) map[string]any {
	out := maps.Clone(a)
	if out == nil {
		out = map[string]any{}
	}
	for k, v := range b {
		switch k {
		case "properties":
			props := maps.Clone(asMap(out["properties"]))
			if props == nil {
				props = map[string]any{}
			}
			maps.Copy(props, asMap(v))
			out[k] = props
		case "required":
			out[k] = union(out[k], v)
		default:
			if _, ok := out[k]; !ok || k != "description" {
				out[k] = v
			}
		}
	}
	if _, ok := out["properties"]; ok {
		if _, ok := out["type"]; !ok {
			out["type"] = "object"
		}
	}
	return out
}

func union(a, b any) []any {
	var out []any
	for _, list := range []any{a, b} {
		items, _ := list.([]any)
		for _, item := range items {
			if !slices.Contains(out, item) {
				out = append(out, item)
			}
		}
	}
	return out
}

func asMap(v any) map[string]any {
	m, _ := v.(map[string]any)
	return m
}

func without(m map[string]any, key string) map[string]any {
	out := maps.Clone(m)
	delete(out, key)
	return out
}
