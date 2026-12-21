package main

import (
	"fmt"
	"net/url"
	"sort"
	"strconv"
	"strings"
)

// operationsTestFile returns a test file that calls every generated method once. Each
// call comes with the request the document says it makes, worked out here from the
// document's method, path and parameter names rather than from the generated code:
// the test in rms/operations_test.go sends the call to a server that records the
// request, and compares.
func operationsTestFile(api *API) string {
	var b strings.Builder
	b.WriteString(header)
	b.WriteString("package rms_test\n\n")
	b.WriteString("import (\n\t\"context\"\n\t\"net/url\"\n\t\"slices\"\n\n\t\"github.com/slimcdk/go-teltonika/rms\"\n)\n\n")
	b.WriteString("// operations calls every operation of the RMS API once.\n")
	b.WriteString("var operations = []operation{\n")
	for _, s := range api.Services {
		for _, m := range s.Methods {
			operationCase(&b, s, m)
		}
	}
	b.WriteString("}\n")
	return b.String()
}

func operationCase(b *strings.Builder, s *Service, m *Method) {
	id := m.OperationID
	if id == "" {
		id = m.HTTPMethod + " " + m.Path
	}
	args := []string{"ctx"}
	path := m.Path
	query := url.Values{}
	// The devices the Job must remember: those the request names.
	wantDevices := ""
	for i, p := range m.PathParams {
		lit, sent := sampleArg(p.GoType, i)
		args = append(args, lit)
		path = strings.Replace(path, "{"+p.Wire+"}", url.PathEscape(sent), 1)
		if src := m.JobDevices; src != nil && src.Param == p.GoName {
			wantDevices = lit
		}
	}
	var reqQuery []string
	for i, p := range m.ReqQuery {
		lit, sent := sampleArg(p.GoType, 10+i)
		args = append(args, lit)
		reqQuery = append(reqQuery, p.Wire, sent)
	}
	body := ""
	if m.Body != nil {
		fields := ""
		if src := m.JobDevices; src != nil && src.Field != "" {
			switch src.Type {
			case "[]int64":
				fields, wantDevices = src.Field+": []int64{5, 6}", "5, 6"
			case "int64":
				fields, wantDevices = src.Field+": 5", "5"
			default:
				fields, wantDevices = src.Field+": new(int64(5))", "5"
			}
		}
		args = append(args, "&rms."+m.Body.Type.Name+"{"+fields+"}")
		body = "json"
		if m.Body.Multipart {
			body = "multipart"
		}
	}
	if m.Params != nil {
		var fields []string
		for i, f := range m.Params.Fields {
			lit, sent := sampleField(f, i)
			fields = append(fields, f.Name+": "+lit)
			for _, v := range sent {
				query.Add(f.JSON, v)
			}
		}
		args = append(args, "&rms."+m.Params.Name+"{"+strings.Join(fields, ", ")+"}")
	}
	// Required query parameters are set after the optional ones, and win.
	for i := 0; i < len(reqQuery); i += 2 {
		query.Set(reqQuery[i], reqQuery[i+1])
	}

	fmt.Fprintf(b, "\t{\n\t\tid: %q, method: %q, path: %q,\n", id, m.HTTPMethod, path)
	if len(query) > 0 {
		keys := make([]string, 0, len(query))
		for k := range query {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		var entries []string
		for _, k := range keys {
			entries = append(entries, fmt.Sprintf("%q: {%s}", k, quoteAll(query[k])))
		}
		fmt.Fprintf(b, "\t\tquery: url.Values{%s},\n", strings.Join(entries, ", "))
	}
	if body != "" {
		fmt.Fprintf(b, "\t\tbody: %q,\n", body)
	}
	if answer := sampleAnswer(m); answer != "" {
		fmt.Fprintf(b, "\t\tanswer: `%s`,\n", answer)
	}
	call := "c." + s.Field + "." + m.Name + "(" + strings.Join(args, ", ") + ")"
	fmt.Fprintf(b, "\t\tcall: func(ctx context.Context, c *rms.Client) error {\n%s\t\t},\n\t},\n", callBody(m, call, wantDevices))
}

// sampleArg returns a Go literal for an argument of a basic type, and the text the
// request carries for it. Text arguments need escaping in a path.
func sampleArg(goType string, n int) (lit, sent string) {
	switch goType {
	case "int64":
		v := strconv.Itoa(101 + n)
		return v, v
	case "float64":
		return "1.5", "1.5"
	case "bool":
		return "true", "true"
	}
	v := fmt.Sprintf("a b/%d", n)
	return strconv.Quote(v), v
}

// sampleField returns a Go literal that sets an optional query parameter, and the
// values the query carries for it.
func sampleField(f *Field, n int) (lit string, sent []string) {
	switch f.Kind {
	case "int":
		v := strconv.Itoa(7 + n)
		return v, []string{v}
	case "float":
		return "2.5", []string{"2.5"}
	case "bool":
		return "new(true)", []string{"true"}
	case "ints":
		return f.Type + "{1, 2}", []string{"1", "2"}
	case "strings":
		return f.Type + `{"a", "b"}`, []string{"a", "b"}
	}
	v := fmt.Sprintf("v%d", n)
	return strconv.Quote(v), []string{v}
}

// sampleAnswer returns a successful answer of the kind the method decodes, or "" for
// a file.
func sampleAnswer(m *Method) string {
	var data string
	var meta []string
	switch m.Result.Kind {
	case ResultDownload:
		return ""
	case ResultObject:
		if m.Result.Unwrapped {
			return `{"success":true}`
		}
		data = "{}"
	case ResultList:
		data = "[]"
	case ResultPage:
		data = "[]"
		meta = append(meta, `"total":0`)
	case ResultScalar:
		switch m.Result.Type {
		case "string":
			data = `"x"`
		case "bool":
			data = "true"
		default:
			data = "1"
		}
	case ResultMetaID:
		meta = append(meta, `"id":5`)
	}
	if m.Result.Job {
		meta = append(meta, `"channel":"c1"`)
	}
	answer := `{"success":true`
	if data != "" {
		answer += `,"data":` + data
	}
	if len(meta) > 0 {
		answer += `,"meta":{` + strings.Join(meta, ",") + "}"
	}
	return answer + "}"
}

// callBody returns the body of a case's call function: it makes the call and checks
// the results that come from the answer's meta object or from a file. A Job must have
// the answer's channel and the devices the request names, wantDevices, and no others.
func callBody(m *Method, call, wantDevices string) string {
	const check = "\t\t\tif err == nil && %s {\n\t\t\t\treturn unexpected(%s)\n\t\t\t}\n\t\t\treturn err\n"
	job := `(job.Channel != "c1" || !slices.Equal(job.Devices, []int64{` + wantDevices + `}))`
	switch {
	case m.Result.Kind == ResultNone:
		return "\t\t\treturn " + call + "\n"
	case m.Result.Kind == ResultJob:
		return "\t\t\tjob, err := " + call + "\n" + fmt.Sprintf(check, job, "job")
	case m.Result.Job:
		return "\t\t\t_, job, err := " + call + "\n" + fmt.Sprintf(check, job, "job")
	case m.Result.Kind == ResultMetaID:
		return "\t\t\tid, err := " + call + "\n" + fmt.Sprintf(check, "id != 5", "id")
	case m.Result.Kind == ResultDownload:
		return "\t\t\tfile, err := " + call + "\n" + fmt.Sprintf(check, `(file.FileName != "f.bin" || string(file.Data) != "file")`, "file")
	case m.Result.Kind == ResultPage:
		return "\t\t\tpage, err := " + call + "\n" + fmt.Sprintf(check, "page == nil", "page")
	}
	return "\t\t\t_, err := " + call + "\n\t\t\treturn err\n"
}

func quoteAll(vs []string) string {
	q := make([]string, len(vs))
	for i, v := range vs {
		q[i] = strconv.Quote(v)
	}
	return strings.Join(q, ", ")
}
