package main

import (
	"fmt"
	"slices"
	"sort"
	"strconv"
	"strings"
)

// The model the emitter writes Go code from.

type API struct {
	Services   []*Service
	Types      []*TypeDef
	Warnings   []string
	Duplicates []string
}

type Service struct {
	Field    string // field of Client, such as "Devices"
	TypeName string // such as "DevicesService"
	Tags     []string
	Category string
	Methods  []*Method
}

type Method struct {
	Service     *Service
	Name        string
	HTTPMethod  string
	Path        string
	OperationID string
	Tag         string // the operation's first tag, which Teltonika's reference groups it by
	Deprecated  bool
	PathParams  []*Param
	ReqQuery    []*Param // required query parameters, passed as arguments
	Params      *TypeDef // optional query parameters
	Body        *Body
	Result      Result
	Paged       bool
	Partial     bool // RMS may answer 207 Multi-Status
	// JobDevices says where the request of a background job names its devices, or is
	// nil when it does not.
	JobDevices *DeviceSource
}

// DeviceSource is where a request names the devices of a background job: a path
// parameter, or a field of the body.
type DeviceSource struct {
	Param string // Go name of the path parameter
	Field string // Go name of the body's field
	Type  string // the field's Go type: "[]int64", "int64" or "*int64"
}

type Param struct {
	Wire   string
	GoName string
	GoType string
	Doc    string
}

type Body struct {
	Multipart bool
	Type      *TypeDef
	Required  bool
}

// Result kinds.
const (
	ResultNone     = "none"     // error only
	ResultObject   = "object"   // *T
	ResultList     = "list"     // []T
	ResultPage     = "page"     // *Page[T]
	ResultScalar   = "scalar"   // T
	ResultJob      = "job"      // *Job
	ResultDownload = "download" // *Download
	ResultMetaID   = "metaid"   // int64 from meta.id
)

type Result struct {
	Kind      string
	Type      string // Go type of the object, the list entry or the scalar
	Job       bool   // the answer also carries a status channel
	Unwrapped bool   // the object is the answer itself, not its "data"
}

type TypeDef struct {
	Name     string
	Kind     string // "struct", "params" or "multipart"
	Fields   []*Field
	Raw      bool // keeps the raw JSON in a Raw field
	Sig      string
	Curated  bool
	Request  bool
	Comment  string
	Elements []string // enum doc
}

type Field struct {
	Name     string
	JSON     string
	Type     string
	Tag      string
	Doc      string
	Required bool
	Kind     string   // params and multipart: how to encode
	Enum     []string // allowed text values, for constants
}

// Builder turns a document into the model, following an API's naming configuration.
type Builder struct {
	doc     *Document
	cfg     *Config
	api     *API
	byName  map[string]*TypeDef
	bySig   map[string]*TypeDef
	service map[string]*Service
}

// Config is what an API's naming and grouping is decided by. See rmsConfig.
type Config struct {
	// Services maps an operation tag to the Client field it lands in.
	Services map[string]string
	// Categories maps a Client field to the heading it is listed under.
	Categories map[string]string
	// CategoryOrder orders the headings.
	CategoryOrder []string
	// Methods maps "METHOD /path" to a method name, overriding the derived one.
	Methods map[string]string
	// Moves maps "METHOD /path" to "Service" to put an operation in another service.
	Moves map[string]string
	// Results maps "METHOD /path" to the name of its result type, or its list entry.
	Results map[string]string
	// Requests maps "METHOD /path" to the name of its request body type, or the entry
	// type of its "data" list.
	Requests map[string]string
	// Skip lists "METHOD /path" of operations that are not generated.
	Skip map[string]bool
	// FieldTypes overrides the Go type of a field, by "Type.json_name", where the
	// document's type is wrong.
	FieldTypes map[string]string
	// ListResults lists "METHOD /path" of operations whose "data" is a list of the
	// object the document describes.
	ListResults map[string]bool
}

func NewBuilder(doc *Document, cfg *Config) *Builder {
	return &Builder{doc: doc, cfg: cfg, api: &API{}, byName: map[string]*TypeDef{}, bySig: map[string]*TypeDef{}, service: map[string]*Service{}}
}

func (b *Builder) warn(format string, args ...any) {
	b.api.Warnings = append(b.api.Warnings, fmt.Sprintf(format, args...))
}

// Build walks every operation of the document.
func (b *Builder) Build() (*API, error) {
	paths := make([]string, 0, len(b.doc.Paths))
	for p := range b.doc.Paths {
		paths = append(paths, p)
	}
	sort.Strings(paths)
	for _, p := range paths {
		item := b.doc.Paths[p]
		for _, mo := range item.operations() {
			key := mo.Method + " " + p
			if b.cfg.Skip[key] {
				continue
			}
			if err := b.operation(p, item, mo.Method, mo.Op); err != nil {
				return nil, fmt.Errorf("%s: %w", key, err)
			}
		}
	}
	for _, s := range b.api.Services {
		sort.Slice(s.Methods, func(i, j int) bool { return s.Methods[i].Name < s.Methods[j].Name })
		seen := map[string]*Method{}
		for _, m := range s.Methods {
			if prev, dup := seen[m.Name]; dup {
				b.api.Duplicates = append(b.api.Duplicates, fmt.Sprintf("service %s: method %s for both %s %s and %s %s", s.Field, m.Name, prev.HTTPMethod, prev.Path, m.HTTPMethod, m.Path))
				m.Name += "Dup"
			}
			seen[m.Name] = m
		}
	}
	order := map[string]int{}
	for i, c := range b.cfg.CategoryOrder {
		order[c] = i
	}
	sort.SliceStable(b.api.Services, func(i, j int) bool {
		a, c := b.api.Services[i], b.api.Services[j]
		if order[a.Category] != order[c.Category] {
			return order[a.Category] < order[c.Category]
		}
		return a.Field < c.Field
	})
	return b.api, nil
}

func (b *Builder) serviceFor(key, tag string) *Service {
	field := b.cfg.Moves[key]
	if field == "" {
		field = b.cfg.Services[tag]
	}
	if field == "" {
		field = exported(tag)
		b.warn("tag %q has no service name; using %s", tag, field)
	}
	s := b.service[field]
	if s == nil {
		s = &Service{Field: field, TypeName: field + "Service", Category: b.cfg.Categories[field]}
		if s.Category == "" {
			s.Category = "Other"
		}
		b.service[field] = s
		b.api.Services = append(b.api.Services, s)
	}
	if !slices.Contains(s.Tags, tag) {
		s.Tags = append(s.Tags, tag)
	}
	return s
}

func (b *Builder) operation(path string, item *PathItem, httpMethod string, op *Operation) error {
	key := httpMethod + " " + path
	tag := "default"
	if len(op.Tags) > 0 {
		tag = op.Tags[0]
	}
	svc := b.serviceFor(key, tag)
	m := &Method{Service: svc, HTTPMethod: httpMethod, Path: path, OperationID: op.OperationID, Deprecated: op.Deprecated}
	if len(op.Tags) > 0 {
		m.Tag = op.Tags[0]
	}

	// Parameters: those of the path item, overridden by the operation's.
	params := map[string]*Parameter{}
	var order []string
	for _, list := range [][]*Parameter{item.Parameters, op.Parameters} {
		for _, p := range list {
			p = b.doc.parameter(p)
			if p == nil || p.Name == "" {
				continue
			}
			k := p.In + ":" + p.Name
			if _, ok := params[k]; !ok {
				order = append(order, k)
			}
			params[k] = p
		}
	}
	var optional []*Parameter
	names := map[string]bool{}
	for _, k := range order {
		p := params[k]
		switch p.In {
		case "path":
			if !strings.Contains(path, "{"+p.Name+"}") {
				// The document declares a filter as a path parameter that the path has no
				// place for: send it as an optional query parameter.
				names[p.Name] = true
				q := *p
				q.In, q.Required = "query", false
				optional = append(optional, &q)
				continue
			}
			m.PathParams = append(m.PathParams, b.param(p, names))
		case "query":
			names[p.Name] = true
			if p.Required {
				m.ReqQuery = append(m.ReqQuery, b.param(p, names))
			} else {
				optional = append(optional, p)
			}
		}
	}
	// Path parameters in the order the path names them.
	sort.SliceStable(m.PathParams, func(i, j int) bool {
		return strings.Index(path, "{"+m.PathParams[i].Wire+"}") < strings.Index(path, "{"+m.PathParams[j].Wire+"}")
	})
	m.Paged = names["limit"] && names["offset"]

	m.Name = b.methodName(svc, key, httpMethod, path, op)

	if len(optional) > 0 {
		m.Params = b.paramsType(svc.Field+m.Name+"Params", optional)
	}
	if err := b.requestBody(m, key, op); err != nil {
		return err
	}
	b.result(m, key, op)
	_, m.Partial = op.Responses["207"]
	if m.Result.Job || m.Result.Kind == ResultJob {
		m.JobDevices = jobDevices(m)
	}
	svc.Methods = append(svc.Methods, m)
	return nil
}

func (b *Builder) param(p *Parameter, taken map[string]bool) *Param {
	s := b.doc.schema(p.Schema)
	t := "string"
	if s != nil {
		switch s.Type {
		case "integer":
			t = "int64"
		case "number":
			t = "float64"
		case "boolean":
			t = "bool"
		}
	}
	name := unexported(p.Name)
	if name == "type" || name == "type_" {
		name = "kind"
	}
	return &Param{Wire: p.Name, GoName: name, GoType: t, Doc: enumDoc(s)}
}

// paramsType builds the struct of a method's optional query parameters.
func (b *Builder) paramsType(name string, ps []*Parameter) *TypeDef {
	td := &TypeDef{Name: name, Kind: "params"}
	seen := map[string]bool{}
	for _, p := range ps {
		s := b.doc.schema(p.Schema)
		if s == nil {
			s = &Schema{Type: "string"}
		}
		f := &Field{Name: exported(p.Name), JSON: p.Name, Doc: enumDoc(s), Enum: enumStrings(s)}
		if rest, ok := strings.CutPrefix(p.Name, "ne:"); ok {
			f.Name = "Not" + exported(rest)
		}
		for seen[f.Name] {
			f.Name += "_"
		}
		seen[f.Name] = true
		switch s.Type {
		case "integer":
			f.Type, f.Kind = "int64", "int"
		case "number":
			f.Type, f.Kind = "float64", "float"
		case "boolean":
			f.Type, f.Kind = "*bool", "bool"
		case "array":
			it := b.doc.schema(s.Items)
			if it != nil && it.Type == "integer" {
				f.Type, f.Kind = "[]int64", "ints"
			} else {
				f.Type, f.Kind = "[]string", "strings"
			}
		default:
			f.Type, f.Kind = "string", "string"
		}
		td.Fields = append(td.Fields, f)
	}
	return b.addType(td)
}

func (b *Builder) requestBody(m *Method, key string, op *Operation) error {
	rb := b.doc.requestBody(op.RequestBody)
	if rb == nil || len(rb.Content) == 0 {
		return nil
	}
	if mt, ok := rb.Content["multipart/form-data"]; ok {
		td := &TypeDef{Name: m.Service.Field + m.Name + "Request", Kind: "multipart", Request: true}
		if n := b.cfg.Requests[key]; n != "" {
			td.Name, td.Curated = n, true
		}
		s := b.doc.flatten(mt.Schema)
		for _, name := range s.orderedProperties() {
			ps := b.doc.flatten(s.Properties[name])
			f := &Field{Name: exported(name), JSON: name, Required: s.isRequired(name), Doc: enumDoc(ps), Enum: enumStrings(ps)}
			switch {
			case ps.Type == "string" && ps.FormatString() == "binary":
				f.Type, f.Kind = "io.Reader", "file"
				td.Fields = append(td.Fields, f, &Field{Name: f.Name + "Name", JSON: name, Type: "string", Kind: "filename"})
				continue
			case ps.Type == "integer":
				f.Type, f.Kind = "int64", "int"
			case ps.Type == "boolean":
				f.Type, f.Kind = "*bool", "bool"
			case ps.Type == "array":
				f.Type, f.Kind = "[]string", "strings"
			default:
				f.Type, f.Kind = "string", "string"
			}
			td.Fields = append(td.Fields, f)
		}
		b.addType(td)
		m.Body = &Body{Multipart: true, Type: td, Required: rb.Required}
		return nil
	}
	mt, ok := rb.Content["application/json"]
	if !ok {
		for _, v := range rb.Content {
			mt = v
			break
		}
	}
	if mt == nil || mt.Schema == nil {
		return nil
	}
	name := m.Service.Field + m.Name + "Request"
	s := b.doc.flatten(mt.Schema)
	// A configured name names the entries of a body of {"data": [...]}, or else the
	// body itself.
	entry := ""
	if n := b.cfg.Requests[key]; n != "" {
		if d := b.doc.flatten(s.Properties["data"]); d != nil && d.Type == "array" {
			entry = n
		} else {
			name = n
		}
	}
	t := b.structType(s, name, true, entry)
	if !strings.HasPrefix(t, "*") && !strings.HasPrefix(t, "[]") && b.byName[t] == nil {
		// Not an object: no body type to speak of.
		return nil
	}
	td := b.byName[strings.TrimPrefix(t, "*")]
	if td == nil {
		return nil
	}
	td.Request = true
	m.Body = &Body{Type: td, Required: rb.Required}
	return nil
}

// structType returns the Go type of an object schema, naming it name. entry, when
// set, names the entries of a "data" list property.
func (b *Builder) structType(s *Schema, name string, request bool, entry string) string {
	s = b.doc.flatten(s)
	if s.Type != "object" && len(s.Properties) == 0 {
		return b.goType(s, name, request, false)
	}
	if len(s.Properties) == 0 {
		return "json.RawMessage"
	}
	td := &TypeDef{Name: name, Kind: "struct", Request: request}
	for _, pname := range s.orderedProperties() {
		ps := b.doc.flatten(s.Properties[pname])
		req := s.isRequired(pname)
		childName := name + exported(pname)
		if entry != "" && pname == "data" {
			childName = entry
		}
		var t string
		if ps.Type == "array" {
			itemName := singularName(childName)
			if entry != "" && pname == "data" {
				itemName = entry
			}
			t = "[]" + b.elemType(b.doc.flatten(ps.Items), itemName, request)
		} else {
			t = b.goType(ps, childName, request, req)
		}
		f := &Field{Name: exported(pname), JSON: pname, Type: t, Required: req, Doc: enumDoc(ps), Enum: enumStrings(ps)}
		if request && !req {
			switch {
			case strings.HasPrefix(t, "[]") || strings.HasPrefix(t, "map[") || t == "json.RawMessage":
				f.Tag = fmt.Sprintf("`json:\"%s,omitzero\"`", pname)
			default:
				if !strings.HasPrefix(t, "*") {
					f.Type = "*" + t
				}
				f.Tag = fmt.Sprintf("`json:\"%s,omitempty\"`", pname)
			}
		} else {
			f.Tag = fmt.Sprintf("`json:\"%s\"`", pname)
		}
		td.Fields = append(td.Fields, f)
	}
	dedupeFieldNames(td)
	for _, f := range td.Fields {
		if t, ok := b.cfg.FieldTypes[name+"."+f.JSON]; ok {
			f.Type = t
		}
	}
	return "*" + b.addType(td).Name
}

func singularName(s string) string {
	ws := words(s)
	if len(ws) == 0 {
		return s
	}
	// Singularize the last word only.
	last := exported(ws[len(ws)-1])
	return strings.TrimSuffix(s, last) + singular(last)
}

// elemType is the Go type of a list entry: objects by value, not by pointer.
func (b *Builder) elemType(s *Schema, name string, request bool) string {
	t := b.goType(s, name, request, true)
	return strings.TrimPrefix(t, "*")
}

// goType maps a schema to a Go type. required tells whether a scalar that the
// document marks nullable is a pointer in answers.
func (b *Builder) goType(s *Schema, name string, request, required bool) string {
	s = b.doc.flatten(s)
	if len(s.OneOf) > 0 || len(s.AnyOf) > 0 {
		return "json.RawMessage"
	}
	var t string
	switch s.Type {
	case "string":
		t = "string"
	case "integer":
		t = "int64"
	case "number":
		t = "float64"
	case "boolean":
		t = "bool"
	case "array":
		return "[]" + b.elemType(b.doc.flatten(s.Items), singularName(name), request)
	case "object", "":
		if len(s.Properties) > 0 {
			return b.structType(s, name, request, "")
		}
		if ap, ok := s.AdditionalProperties.(map[string]any); ok && len(ap) > 0 {
			return "map[string]any"
		}
		return "json.RawMessage"
	default:
		t = "json.RawMessage"
	}
	if s.Nullable && !request {
		return "*" + t
	}
	return t
}

// addType registers a struct, reusing an identical one under a derived name and
// renaming a clash.
func (b *Builder) addType(td *TypeDef) *TypeDef {
	td.Sig = signature(td)
	// Answers share identical types; request bodies get their own, named after their
	// method, so a body's name always says what it is for.
	if prev, ok := b.bySig[td.Sig]; ok && !td.Curated && !td.Request && !prev.Request && td.Kind == "struct" && prev.Kind == "struct" {
		return prev
	}
	base := td.Name
	for i := 2; b.byName[td.Name] != nil; i++ {
		if b.byName[td.Name].Sig == td.Sig {
			return b.byName[td.Name]
		}
		td.Name = base + strconv.Itoa(i)
	}
	if td.Name != base {
		b.warn("type %s exists with other fields; named this one %s", base, td.Name)
	}
	b.byName[td.Name] = td
	if _, ok := b.bySig[td.Sig]; !ok {
		b.bySig[td.Sig] = td
	}
	b.api.Types = append(b.api.Types, td)
	return td
}

func signature(td *TypeDef) string {
	parts := make([]string, 0, len(td.Fields))
	for _, f := range td.Fields {
		parts = append(parts, f.Name+"="+f.JSON+":"+f.Type+":"+f.Kind+":"+f.Tag)
	}
	sort.Strings(parts)
	return td.Kind + "{" + strings.Join(parts, ",") + "}"
}

func dedupeFieldNames(td *TypeDef) {
	seen := map[string]bool{"Raw": true}
	for _, f := range td.Fields {
		for seen[f.Name] {
			f.Name += "_"
		}
		seen[f.Name] = true
	}
}

// result decides what a method returns, from its first successful answer.
func (b *Builder) result(m *Method, key string, op *Operation) {
	codes := make([]string, 0, len(op.Responses))
	for c := range op.Responses {
		if strings.HasPrefix(c, "2") {
			codes = append(codes, c)
		}
	}
	sort.Strings(codes)
	m.Result = Result{Kind: ResultNone}
	for _, c := range codes {
		r := b.doc.response(op.Responses[c])
		if r == nil || len(r.Content) == 0 {
			continue
		}
		mt, isJSON := r.Content["application/json"]
		if !isJSON {
			m.Result = Result{Kind: ResultDownload}
			return
		}
		s := b.doc.flatten(mt.Schema)
		meta := b.doc.flatten(s.Properties["meta"])
		if _, ok := meta.Properties["channel"]; ok {
			m.Result.Job = true
		}
		data, hasData := s.Properties["data"]
		if !hasData {
			if m.Result.Job {
				m.Result.Kind = ResultJob
			} else if _, ok := meta.Properties["id"]; ok {
				m.Result.Kind = ResultMetaID
			} else if obj := unwrapped(s); obj != nil {
				// The answer's fields sit beside "success" instead of in "data".
				name := b.cfg.Results[key]
				if name == "" {
					name = m.Service.Field + m.Name + "Result"
				}
				m.Result.Kind, m.Result.Type, m.Result.Unwrapped = ResultObject, b.elemNamed(obj, name, b.cfg.Results[key] != ""), true
			}
			return
		}
		ds := b.doc.flatten(data)
		if b.cfg.ListResults[key] && ds.Type != "array" {
			ds = &Schema{Type: "array", Items: ds}
		}
		name := b.cfg.Results[key]
		curated := name != ""
		switch {
		case ds.Type == "array":
			if name == "" {
				name = m.Service.Field + m.Name + "Item"
			}
			it := b.doc.flatten(ds.Items)
			et := b.elemNamed(it, name, curated)
			if m.Paged {
				m.Result.Kind, m.Result.Type = ResultPage, et
			} else {
				m.Result.Kind, m.Result.Type = ResultList, et
			}
		case len(ds.Properties) > 0 || len(ds.AllOf) > 0:
			if name == "" {
				name = m.Service.Field + m.Name + "Result"
			}
			t := b.elemNamed(ds, name, curated)
			if strings.HasPrefix(t, "json.") || strings.HasPrefix(t, "map[") || strings.HasPrefix(t, "[]") {
				m.Result.Kind, m.Result.Type = ResultScalar, t
			} else {
				m.Result.Kind, m.Result.Type = ResultObject, t
			}
		default:
			m.Result.Kind, m.Result.Type = ResultScalar, b.goType(ds, m.Service.Field+m.Name+"Result", false, true)
		}
		return
	}
}

// elemNamed is the type of an answer's object or list entry, which keeps its raw JSON.
func (b *Builder) elemNamed(s *Schema, name string, curated bool) string {
	if len(s.Properties) == 0 && s.Type != "object" {
		return b.elemType(s, name, false)
	}
	t := b.structType(s, name, false, "")
	t = strings.TrimPrefix(t, "*")
	if td := b.byName[t]; td != nil {
		td.Raw = true
		if curated && td.Name == name {
			td.Curated = true
		}
	}
	return t
}

// methodName derives a method's name from its operation ID, unless the configuration
// names it.
func (b *Builder) methodName(svc *Service, key, httpMethod, path string, op *Operation) string {
	if n := b.cfg.Methods[key]; n != "" {
		return n
	}
	segs := strings.Split(strings.Trim(path, "/"), "/")
	last := segs[len(segs)-1]
	onItem := strings.HasPrefix(last, "{")
	noun := map[string]bool{}
	for _, w := range words(svc.Field) {
		noun[w] = true
		noun[singular(w)] = true
		noun[w+"s"] = true
	}
	var rest []string
	for _, w := range words(op.OperationID) {
		if !noun[w] && !noun[singular(w)] {
			rest = append(rest, w)
		}
	}
	verb := strings.Join(rest, "_")
	switch verb {
	case "get", "all", "list", "":
		switch {
		case httpMethod == "GET" && !onItem:
			return "List"
		case httpMethod == "GET":
			return "Get"
		case httpMethod == "POST":
			return "Create"
		case httpMethod == "PUT":
			return "Update"
		case httpMethod == "DELETE":
			return "Delete"
		}
	case "edit", "update":
		return "Update"
	case "create", "add", "new":
		return "Create"
	case "delete", "remove":
		return "Delete"
	}
	return exported(verb)
}

// enumDoc lists a schema's allowed values for a doc comment.
func enumDoc(s *Schema) string {
	if s == nil || len(s.Enum) == 0 {
		return ""
	}
	vals := make([]string, 0, len(s.Enum))
	for _, v := range s.Enum {
		vals = append(vals, fmt.Sprint(v))
	}
	return "One of: " + strings.Join(vals, ", ") + "."
}

// unwrapped returns an answer schema without its envelope fields, when fields remain.
func unwrapped(s *Schema) *Schema {
	out := &Schema{Type: "object", Properties: map[string]*Schema{}}
	for _, name := range s.orderedProperties() {
		switch name {
		case "success", "meta", "errors":
			continue
		}
		out.Properties[name] = s.Properties[name]
		out.PropertyOrder = append(out.PropertyOrder, name)
	}
	if len(out.Properties) == 0 {
		return nil
	}
	out.Required = s.Required
	return out
}

// enumStrings returns the allowed values of a text schema, or of the entries of a list
// of text.
func enumStrings(s *Schema) []string {
	if s == nil {
		return nil
	}
	if s.Type == "array" && s.Items != nil {
		s = s.Items
	}
	if s.Type != "string" {
		return nil
	}
	var out []string
	for _, v := range s.Enum {
		if t, ok := v.(string); ok && t != "" {
			out = append(out, t)
		}
	}
	return out
}

// jobDevices finds the devices that the request of a background job names: its body's
// "device_id", or the device ID that follows /devices/ in its path. Only operations
// under /devices count: their status channels report per device, by its ID.
func jobDevices(m *Method) *DeviceSource {
	if !strings.HasPrefix(m.Path, "/devices/") && m.Path != "/devices" {
		return nil
	}
	if m.Body != nil && !m.Body.Multipart {
		for _, f := range m.Body.Type.Fields {
			if f.JSON != "device_id" {
				continue
			}
			switch f.Type {
			case "[]int64", "int64", "*int64":
				return &DeviceSource{Field: f.Name, Type: f.Type}
			}
		}
	}
	segs := strings.Split(strings.Trim(m.Path, "/"), "/")
	if len(segs) < 2 || !strings.HasPrefix(segs[1], "{") {
		return nil
	}
	wire := strings.Trim(segs[1], "{}")
	for _, p := range m.PathParams {
		if p.Wire == wire && p.GoType == "int64" {
			return &DeviceSource{Param: p.GoName}
		}
	}
	return nil
}
