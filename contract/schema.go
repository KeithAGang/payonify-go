// Package contract checks hand-written Go types against Payonify's OpenAPI spec.
package contract

import (
	"fmt"
	"maps"
	"os"
	"reflect"
	"slices"
	"strings"

	"go.yaml.in/yaml/v3"
)

const refPrefix = "#/components/schemas/"

// Spec holds components.schemas from the OpenAPI file, and the JSON bodies of its operations.
type Spec struct {
	Schemas map[string]*Schema
	paths   map[string]map[string]*operation
}

// operation keeps the two JSON schemas PathSchema serves.
type operation struct {
	RequestBody struct {
		Content map[string]struct {
			Schema *Schema `yaml:"schema"`
		} `yaml:"content"`
	} `yaml:"requestBody"`
	Responses map[string]struct {
		Content map[string]struct {
			Schema *Schema `yaml:"schema"`
		} `yaml:"content"`
	} `yaml:"responses"`
}

// Schema is the part of a JSON schema the checker reads.
type Schema struct {
	Ref                  string             `yaml:"$ref"`
	Type                 any                `yaml:"type"`
	AnyOf                []*Schema          `yaml:"anyOf"`
	Properties           map[string]*Schema `yaml:"properties"`
	Items                *Schema            `yaml:"items"`
	AdditionalProperties any                `yaml:"additionalProperties"`
	Enum                 []any              `yaml:"enum"`
}

// LoadSpec reads the OpenAPI file at path.
func LoadSpec(path string) (*Spec, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var doc struct {
		Components struct {
			Schemas map[string]*Schema `yaml:"schemas"`
		} `yaml:"components"`
		Paths map[string]map[string]*operation `yaml:"paths"`
	}
	if err := yaml.Unmarshal(raw, &doc); err != nil {
		return nil, fmt.Errorf("parse %s: %w", path, err)
	}
	return &Spec{Schemas: doc.Components.Schemas, paths: doc.Paths}, nil
}

// is reports whether the schema's type is, or lists, want.
func (s *Schema) is(want string) bool {
	switch t := s.Type.(type) {
	case string:
		return t == want
	case []any:
		return slices.Contains(t, any(want))
	}
	return false
}

// diffSchema lists every disagreement between v and the named schema, sorted and unique.
func diffSchema(sp *Spec, name string, v any) []string {
	return diffRoot(sp, name, sp.Schemas[name], v)
}

// diffRoot is diffSchema for a schema the caller already holds. name roots the paths in messages.
func diffRoot(sp *Spec, name string, root *Schema, v any) []string {
	if root == nil {
		return []string{fmt.Sprintf("no schema %q in spec", name)}
	}
	d := &differ{sp: sp, out: map[string]bool{}}
	t := reflect.TypeOf(v)
	if t != nil && t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	if t == nil || t.Kind() != reflect.Struct {
		d.add("%s: unsupported schema shape: Go value is %v, not a struct", name, t)
	} else {
		d.walk(name, root, t, "", nil)
		d.floats(name, t, nil)
	}
	return slices.Sorted(maps.Keys(d.out))
}

type differ struct {
	sp  *Spec
	out map[string]bool
}

func (d *differ) add(format string, args ...any) { d.out[fmt.Sprintf(format, args...)] = true }

// resolve follows $ref and single-branch anyOf until it reaches a schema with a body.
func (d *differ) resolve(path string, s *Schema) *Schema {
	if s.Ref != "" {
		next := d.sp.Schemas[strings.TrimPrefix(s.Ref, refPrefix)]
		if !strings.HasPrefix(s.Ref, refPrefix) || next == nil {
			d.add("%s: unsupported schema shape: ref %q", path, s.Ref)
			return nil
		}
		return d.resolve(path, next)
	}
	if len(s.AnyOf) > 0 {
		live := slices.DeleteFunc(slices.Clone(s.AnyOf), func(b *Schema) bool { return b.is("null") })
		if len(live) != 1 {
			d.add("%s: unsupported schema shape: anyOf with %d non-null branches", path, len(live))
			return nil
		}
		return d.resolve(path, live[0])
	}
	return s
}

// walk compares schema s with Go type t. goName and goType name the field that holds t, for messages.
func (d *differ) walk(path string, s *Schema, t reflect.Type, goName string, goType reflect.Type) {
	if s = d.resolve(path, s); s == nil {
		return
	}
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	if goType == nil {
		goType = t
	}
	d.scalar(path, s, t, goName, goType)
	switch {
	case s.is("array") && s.Items != nil:
		if t.Kind() == reflect.Slice || t.Kind() == reflect.Array {
			d.walk(path+"[]", s.Items, t.Elem(), goName, goType)
		} else if it := d.resolve(path, s.Items); it != nil && it.Properties != nil {
			d.add("%s: spec has a nested object, Go field %s is %v", path, goName, goType)
		}
	case s.is("object") || s.Properties != nil:
		hasProps, hasAdd := s.Properties != nil, s.AdditionalProperties != nil
		switch {
		case !hasProps && !hasAdd: // a bare object is a free-form map, not walked further
			if t.Kind() != reflect.Map || t.Key().Kind() != reflect.String {
				d.add("%s: spec has a free-form object, Go field %s is %v", path, goName, goType)
			}
		case hasProps == hasAdd:
			d.add("%s: unsupported schema shape: object needs exactly one of properties and additionalProperties", path)
		case hasProps && t.Kind() != reflect.Struct:
			d.add("%s: spec has a nested object, Go field %s is %v", path, goName, goType)
		case hasProps:
			d.diffStruct(path, s.Properties, t)
		}
	}
}

// scalar checks that t can hold the schema's integer, boolean or string. Floats are left to the float rule.
// Timestamp is the one struct allowed for an integer. A bool kind may hold a string enum of "true" and "false",
// which is how the spec sends livemode.
func (d *differ) scalar(path string, s *Schema, t reflect.Type, goName string, goType reflect.Type) {
	if t.Kind() == reflect.Float32 || t.Kind() == reflect.Float64 {
		return // the float rule already reports it
	}
	for _, c := range []struct {
		spec string
		ok   bool
	}{
		{"integer", t.Kind() == reflect.Int64 || t.Kind() == reflect.Struct && t.Name() == "Timestamp"},
		{"boolean", t.Kind() == reflect.Bool},
		{"string", t.Kind() == reflect.String || t.Kind() == reflect.Bool && s.isBoolEnum()},
	} {
		if s.is(c.spec) && !c.ok {
			d.add("%s: spec type %s, Go field %s is %v", path, c.spec, goName, goType)
		}
	}
}

// isBoolEnum reports an enum of exactly "true" and "false".
func (s *Schema) isBoolEnum() bool {
	return len(s.Enum) == 2 && slices.Contains(s.Enum, any("true")) && slices.Contains(s.Enum, any("false"))
}

func (d *differ) diffStruct(path string, props map[string]*Schema, t reflect.Type) {
	byName := map[string]reflect.StructField{}
	for _, f := range fieldsOf(t) {
		name, _, _ := strings.Cut(f.Tag.Get("json"), ",")
		switch {
		case name == "":
			d.add("%s.%s: Go field has no json tag", path, f.Name)
		case props[name] == nil:
			d.add("%s.%s: Go field %s is not in spec", path, name, f.Name)
		default:
			byName[name] = f
		}
	}
	for name, ps := range props {
		if f, ok := byName[name]; ok {
			d.walk(path+"."+name, ps, f.Type, f.Name, f.Type)
		} else {
			d.add("%s.%s: in spec, no Go field", path, name)
		}
	}
}

// floats reports every float field reachable from struct type t, whatever the schema says.
func (d *differ) floats(path string, t reflect.Type, stack []reflect.Type) {
	if slices.Contains(stack, t) {
		return
	}
	stack = append(stack, t)
	for _, f := range fieldsOf(t) {
		name, _, _ := strings.Cut(f.Tag.Get("json"), ",")
		if name == "" {
			name = f.Name
		}
		fpath := path + "." + name
		for ft := f.Type; ; ft = ft.Elem() {
			switch ft.Kind() {
			case reflect.Pointer, reflect.Slice, reflect.Array, reflect.Map:
				if ft.Kind() == reflect.Slice || ft.Kind() == reflect.Array {
					fpath += "[]"
				}
				continue
			case reflect.Float32, reflect.Float64:
				d.add("%s: Go field %s is %v; floats are not allowed (money is int64 minor units)", path, f.Name, f.Type)
			case reflect.Struct:
				d.floats(fpath, ft, stack)
			}
			break
		}
	}
}

// fieldsOf returns the exported fields encoding/json would see, flattening untagged embedded structs.
func fieldsOf(t reflect.Type) []reflect.StructField {
	var out []reflect.StructField
	for f := range t.Fields() {
		tag := f.Tag.Get("json")
		name, _, _ := strings.Cut(tag, ",")
		if tag == "-" {
			continue
		}
		if ft := f.Type; f.Anonymous && name == "" {
			if ft.Kind() == reflect.Pointer {
				ft = ft.Elem()
			}
			if ft.Kind() == reflect.Struct {
				out = append(out, fieldsOf(ft)...)
				continue
			}
		}
		if f.IsExported() {
			out = append(out, f)
		}
	}
	return out
}

// PathSchema returns the inline application/json schema of an operation: the request body's when which is
// "request", the 200 response's when which is "200". It returns nil when the path, method or schema is absent.
func (sp *Spec) PathSchema(path, method, which string) *Schema {
	op := sp.paths[path][method]
	if op == nil {
		return nil
	}
	switch which {
	case "request":
		return op.RequestBody.Content["application/json"].Schema
	case "200":
		return op.Responses["200"].Content["application/json"].Schema
	}
	return nil
}
