package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/eoisa/ensemble/internal/core"
	"github.com/eoisa/ensemble/internal/project"
)

type object = map[string]any
type wire struct {
	schema object
	ts     string
}

var models = map[string]object{}
var types = map[string]string{}
var names = map[string]reflect.Type{}
var placeholders = regexp.MustCompile(`\{(\w+)\}`)
var generic = regexp.MustCompile(`^Page\[(?:.*\.)?([A-Za-z]+)\]$`)

func nullable(x wire) wire {
	return wire{object{"anyOf": []object{x.schema, {"type": "null"}}}, x.ts + " | null"}
}
func encode(t reflect.Type) wire {
	if t == nil {
		return wire{object{}, "void"}
	}
	if t.Kind() == reflect.Func {
		return encode(t.Out(0))
	}
	if t == reflect.TypeFor[time.Time]() {
		return wire{object{"type": "string", "format": "date-time"}, "string"}
	}
	if t == reflect.TypeFor[project.Scalar]() {
		return wire{object{"type": []string{"string", "integer", "boolean"}}, "string | number | boolean"}
	}
	if t == reflect.TypeFor[json.RawMessage]() {
		return wire{object{}, "unknown"}
	}
	switch t.Kind() {
	case reflect.Pointer:
		return nullable(encode(t.Elem()))
	case reflect.String:
		return wire{object{"type": "string"}, "string"}
	case reflect.Bool:
		return wire{object{"type": "boolean"}, "boolean"}
	case reflect.Interface:
		return wire{object{}, "unknown"}
	case reflect.Float32, reflect.Float64:
		return wire{object{"type": "number"}, "number"}
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64, reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		return wire{object{"type": "integer"}, "number"}
	case reflect.Slice, reflect.Array:
		if t.Kind() == reflect.Slice && t.Elem().Kind() == reflect.Uint8 {
			return wire{object{"type": "string", "contentEncoding": "base64"}, "string"}
		}
		elem := encode(t.Elem())
		x := wire{object{"type": "array", "items": elem.schema}, "Array<" + elem.ts + ">"}
		if t.Kind() == reflect.Slice {
			return nullable(x)
		}
		return x
	case reflect.Map:
		elem := encode(t.Elem())
		return nullable(wire{object{"type": "object", "additionalProperties": elem.schema}, "Record<string, " + elem.ts + ">"})
	case reflect.Struct:
		name := generic.ReplaceAllString(t.Name(), "${1}Page")
		pkg := path.Base(t.PkgPath())
		if pkg != "core" && pkg != "main" && pkg != "sdkgen" && name != "" {
			name = strings.ToUpper(pkg[:1]) + pkg[1:] + name
		}
		ref := wire{object{"$ref": "#/components/schemas/" + name}, name}
		if name != "" {
			if prev := names[name]; prev != nil {
				if prev != t {
					panic("duplicate type " + name)
				}
				return ref
			}
			names[name] = t
		}
		props := object{}
		required := []string{}
		var fields []string
		var add func(reflect.Type)
		add = func(v reflect.Type) {
			for i := 0; i < v.NumField(); i++ {
				f := v.Field(i)
				if !f.IsExported() {
					continue
				}
				key, opts, _ := strings.Cut(f.Tag.Get("json"), ",")
				if key == "-" {
					continue
				}
				if key == "" && f.Anonymous && f.Type.Kind() == reflect.Struct {
					add(f.Type)
					continue
				}
				if key == "" {
					key = f.Name
				}
				x := encode(f.Type)
				props[key] = x.schema
				suffix := ""
				if strings.Contains(opts, "omitempty") || strings.Contains(opts, "omitzero") {
					suffix = "?"
				} else {
					required = append(required, key)
				}
				fields = append(fields, fmt.Sprintf("  %q%s: %s", key, suffix, x.ts))
			}
		}
		add(t)
		obj := object{"type": "object", "properties": props}
		if len(required) > 0 {
			obj["required"] = required
		}
		body := "{\n" + strings.Join(fields, "\n") + "\n}"
		if len(fields) == 0 {
			body = "Record<string, never>"
		}
		if name == "" {
			return wire{obj, body}
		}
		types[name] = body
		models[name] = obj
		return ref
	}
	panic(t.String())
}

// Wire values are strings on the query line. Preserve the supported literal
// selectors for callers instead of silently accepting any flag or window.
func queryField(route, key string) wire {
	literals := func(values ...string) wire {
		var types []string
		for _, v := range values {
			types = append(types, fmt.Sprintf("%q", v))
		}
		return wire{object{"type": "string", "enum": values}, strings.Join(types, " | ")}
	}
	switch key {
	case "pools":
		return wire{object{"type": "integer", "enum": []int{1}}, "1"}
	case "latest":
		return wire{object{"type": "boolean"}, "boolean"}
	case "generation":
		return wire{object{"type": "integer", "minimum": 1}, "number"}
	case "stamp":
		return literals("verdict")
	case "trace":
		return literals("seconds")
	case "export":
		return literals("returns")
	case "window":
		if route == "workspaceOutcomes" {
			return literals("5m", "1h", "24h", "7d", "30d")
		}
		return literals("planned")
	case "after":
		if route == "events" || route == "audit" {
			return wire{object{"type": "string", "pattern": "^[0-9]+$"}, "string | number"}
		}
	case "until":
		return wire{object{"type": "string", "format": "date-time"}, "string"}
	}
	return wire{object{"type": "string"}, "string"}
}

func generate() (map[string][]byte, error) {
	var ts, methods, operations bytes.Buffer
	paths := object{}
	fmt.Fprintln(&ts, "// Generated by go run ./cmd/sdkgen. Do not edit.")
	fmt.Fprintln(&operations, "export const operations = {")
	fmt.Fprintln(&methods, "export interface Operations {")
	for _, r := range routes {
		verb := "get"
		if r.Body != nil {
			verb = "post"
		}
		if paths[r.Path] == nil {
			paths[r.Path] = object{}
		}
		item := paths[r.Path].(object)
		if item[verb] != nil {
			return nil, fmt.Errorf("duplicate %s", r.Name)
		}
		result := encode(reflect.TypeOf(r.Result))
		if r.Name == "patch" {
			review := encode(reflect.TypeFor[core.ReviewPatch]())
			result = wire{object{"anyOf": []object{result.schema, review.schema}}, result.ts + " | " + review.ts}
		}
		media, status := "application/json", "200"
		if r.Name == "events" {
			media = "text/event-stream"
			result.ts = "globalThis.Response"
		}
		if r.Name == "endVoice" {
			status = "204"
		}
		if r.Name == "callback" {
			status = "303"
			result.ts = "string"
		}
		response := object{"description": "Success"}
		if r.Result != nil {
			response["content"] = object{media: object{"schema": result.schema}}
		}
		op := object{"operationId": r.Name, "responses": object{status: response, "default": object{"$ref": "#/components/responses/Error"}}}
		switch r.Name {
		case "login", "options", "callback", "health", "ready":
			op["security"] = []object{}
		case "session", "confirm", "logout", "approveTerminal":
			op["security"] = []object{{"session": []string{}}}
		case "exchangeTerminal", "logoutTerminal", "workflows", "workflow", "workflowCommand", "createWorkflow":
			op["security"] = []object{{"bearer": []string{}}}
		}
		switch r.Name {
		case "events":
			op["description"] = "Read change events, then refetch permitted data. Last-Event-ID takes precedence over after."
		case "exchangeTerminal":
			op["description"] = "Send the one-time authorization code as bearer. A verifier is mandatory. Browser cookies and origin headers are rejected."
		case "workflows", "workflow", "workflowCommand", "createWorkflow":
			op["description"] = "Requires a native application grant for this owner. Tool inputs and outputs may be opaque application references."
		case "callback":
			op["description"] = "Browser navigation only. The TypeScript method returns the navigation URL."
		}
		item[verb] = op
		params := []object{}
		args := []string{}
		for _, pair := range placeholders.FindAllStringSubmatch(r.Path, -1) {
			args = append(args, pair[1]+": string | number")
			params = append(params, object{"name": pair[1], "in": "path", "required": true, "schema": object{"type": "string"}})
		}
		var query []string
		for _, q := range strings.Fields(r.Query) {
			field := queryField(r.Name, q)
			query = append(query, q+"?: "+field.ts)
			params = append(params, object{"name": q, "in": "query", "schema": field.schema})
		}
		if len(query) > 0 {
			args = append(args, "query?: { "+strings.Join(query, "; ")+" }")
		}
		for _, header := range []string{"X-Ensemble-View", "X-Ensemble-Device", "X-Ensemble-Delivery", "Idempotency-Key", "Last-Event-ID", "X-Inspection-Purpose"} {
			required := false
			switch header {
			case "X-Ensemble-View":
				required = r.Name == "deliveryChecks" || r.Name == "localSolve"
			case "X-Ensemble-Device":
				required = r.Name == "deliveryChecks" || r.Name == "localSolve"
				if !required && r.Name != "createMission" {
					continue
				}
			case "X-Ensemble-Delivery":
				if r.Name != "deliveryChecks" {
					continue
				}
				required = true
			case "Idempotency-Key":
				if verb != "post" {
					continue
				}
				required = r.Result == receipt || r.Name == "deliveryChecks" || r.Name == "importCorpus"
			case "Last-Event-ID":
				if r.Name != "events" {
					continue
				}
			case "X-Inspection-Purpose":
				if r.Name != "threads" {
					continue
				}
			}
			params = append(params, object{"name": header, "in": "header", "required": required, "schema": object{"type": "string"}})
		}
		op["parameters"] = params
		contentType := "application/json"
		if r.Body != nil {
			body := encode(reflect.TypeOf(r.Body))
			if _, ok := r.Body.(string); ok {
				contentType = "application/x-ndjson"
				body.ts = "string | Blob | Uint8Array<ArrayBuffer>"
			}
			op["requestBody"] = object{"required": true, "content": object{contentType: object{"schema": body.schema}}}
			if body.ts != "Empty" {
				args = append(args, "body: "+body.ts)
			}
		}
		fmt.Fprintf(&operations, "  %s: [%q, %q, %q],\n", r.Name, strings.ToUpper(verb), r.Path, contentType)
		fmt.Fprintf(&methods, "  %s: { args: { %s }; result: %s }\n", r.Name, strings.Join(args, "; "), result.ts)
	}
	fmt.Fprintln(&operations, "} as const")
	fmt.Fprintln(&methods, "}")
	ts.Write(operations.Bytes())
	ts.Write(methods.Bytes())
	for _, name := range slices.Sorted(maps.Keys(types)) {
		fmt.Fprintf(&ts, "export type %s = %s\n", name, types[name])
	}
	errBody := object{"type": "object", "properties": object{"code": object{"type": "string"}, "error": object{"type": "string"}}}
	doc := object{"openapi": "3.1.0", "info": object{"title": "Ensemble", "version": "1.0.0", "description": "Amounts are integer microdollars. Use the same Idempotency-Key for retries of one command. A change event invalidates previous reads. Refetch the affected resources under the current identity."},
		"paths": paths, "security": []object{{"bearer": []string{}}, {"session": []string{}}},
		"components": object{"schemas": models, "securitySchemes": object{"bearer": object{"type": "http", "scheme": "bearer"}, "session": object{"type": "apiKey", "in": "cookie", "name": "__Host-ensemble_session"}}, "responses": object{"Error": object{"description": "400 invalid, 401 signed out, 403 forbidden or reauthenticate, 404 missing, 409 conflict or view_changed, 429 limited, 500 internal error", "content": object{"application/json": object{"schema": errBody}}}}}}
	data, err := json.MarshalIndent(doc, "", "  ")
	return map[string][]byte{"api/openapi.json": append(data, '\n'), "sdk/typescript/src/generated.ts": ts.Bytes()}, err
}
func main() {
	files, err := generate()
	if err != nil {
		panic(err)
	}
	for name, data := range files {
		if err = os.WriteFile(name, data, 0644); err != nil {
			panic(err)
		}
	}
}
