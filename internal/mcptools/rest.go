package mcptools

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/url"
	"reflect"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"

	"github.com/google/jsonschema-go/jsonschema"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	model "github.com/aenix-io/aemarket/pkg/sales"
)

// The tools in the rest_*.go files are declared as tables: each operation
// names the REST route it stands for and which arguments go into the path,
// the query and the body. A call is served in process by the REST handler
// itself, as the signed-in user, so the role check, the validation, the
// service method and the audit entry are the ones of REST by construction.
// internal/server's parity test fails when a route has neither a tool nor a
// written reason not to have one.

// restPrefix is where the REST routes live.
const restPrefix = "/api"

// maxFile is the largest file a tool returns in its answer; REST has no
// such limit.
const maxFile = 10 << 20

// maxAnswer is the largest JSON answer a tool reads.
const maxAnswer = 64 << 20

// args are a call's arguments by name, as they were sent.
type args map[string]json.RawMessage

// op is one operation of a tool: a REST route and where the tool's
// arguments go in it.
type op struct {
	// Name is the value of the tool's selector (action, kind, …) that picks
	// this operation; empty when the tool has only one.
	Name string
	// Route is the method and the path under /api, such as
	// "PATCH /crm/notes/{note_id}": a segment in braces is an argument.
	Route string
	// Query are the arguments sent in the query string. A name ending in ?
	// is a yes/no filter whose "no" is sent too; one ending in .* is an
	// object whose keys become <name>.<key>.
	Query []string
	// Body is the argument sent as the body, or "*" for every argument the
	// path and the query did not take; empty sends no body.
	Body string
	// Need are the arguments the operation refuses to run without, besides
	// those in the path.
	Need []string
	// Confirm refuses the call until confirmed is true: the operation sends
	// or publishes something outside, or cannot be undone.
	Confirm bool
	// Admin marks an operation of the admin role; it is said in the
	// description (REST enforces it).
	Admin bool
	// Doc says what the operation does, when the tool has several.
	Doc string
	// Merge is the read whose answer (at the dotted path MergeAt) the
	// arguments are laid over, for a route that replaces the whole record.
	Merge, MergeAt string
	// Check refuses arguments the route would misread.
	Check func(args) error
	// Build makes a body that is not JSON; it takes the arguments it uses.
	Build func(args) (body []byte, contentType string, header http.Header, err error)
	// File marks an answer that is a file, not JSON.
	File bool
	// Shape changes the answer; it takes the arguments it uses (Local).
	Shape func(args, any) (any, error)
	// Local are the arguments Check and Shape use and REST does not get.
	Local []string
}

// restTool is a tool made of REST operations.
type restTool struct {
	Name, Doc string
	Hints     *mcp.ToolAnnotations
	// By is the argument that picks the operation; "action" when empty.
	By string
	// Args is a value of the struct that describes the arguments.
	Args any
	Ops  []op
}

func (t restTool) by() string {
	if t.By != "" {
		return t.By
	}
	return "action"
}

// restTools are the tools declared over REST routes.
var restTools = sync.OnceValue(func() []restTool {
	return slices.Concat(restAdminTools, restCRMTools, restConferenceTools, restMailTools, restSalesTools, restContentTools, restPortalTools, restStrategyTools)
})

// RESTOp is an operation of a tool made of REST operations, for the parity
// test and the documentation.
type RESTOp struct {
	Tool string
	// By and Name are the argument that picks the operation and its value,
	// empty for a tool with one operation.
	By, Name string
	// Route is "METHOD /api/path" with {name} for every path argument.
	Route string
	// Need are the arguments it does not run without.
	Need           []string
	Admin, Confirm bool
}

// RESTOps lists every operation of the tools made of REST operations.
func RESTOps() []RESTOp {
	var out []RESTOp
	for _, t := range restTools() {
		for _, o := range t.Ops {
			method, path, _ := strings.Cut(o.Route, " ")
			x := RESTOp{Tool: t.Name, Name: o.Name, Route: method + " " + restPrefix + path, Admin: o.Admin, Confirm: o.Confirm,
				Need: append(o.pathArgs(), o.Need...)}
			if o.Name != "" {
				x.By = t.by()
			}
			if o.Body != "" && o.Body != "*" {
				x.Need = append(x.Need, o.Body)
			}
			out = append(out, x)
		}
	}
	return out
}

// compiled is a tool ready to be added to a server.
type compiled struct {
	tool   *mcp.Tool
	schema *jsonschema.Resolved
	spec   restTool
}

// compiledREST builds the schemas once: a server is made for each request.
var compiledREST = sync.OnceValue(func() []compiled {
	out := make([]compiled, 0, len(restTools()))
	for _, t := range restTools() {
		c, err := t.compile()
		if err != nil {
			panic("mcptools: " + t.Name + ": " + err.Error())
		}
		out = append(out, c)
	}
	return out
})

func (t restTool) compile() (compiled, error) {
	s, err := jsonschema.ForType(reflect.TypeOf(t.Args), &jsonschema.ForOptions{TypeSchemas: map[reflect.Type]*jsonschema.Schema{
		// A block's columns hold blocks, a cycle a schema cannot express;
		// the route decodes them strictly.
		reflect.TypeFor[model.Block](): {Type: "object", Description: "a block in the design system of crm_campaign_draft"},
	}})
	if err != nil {
		return compiled{}, err
	}
	// The routes say themselves what is missing, in words; the schema only
	// demands what no operation runs without.
	relax(s)
	if s.Properties == nil {
		s.Properties = map[string]*jsonschema.Schema{}
	}
	desc := t.Doc
	confirm := false
	if len(t.Ops) > 1 {
		names := make([]any, len(t.Ops))
		docs := make([]string, len(t.Ops))
		for i, o := range t.Ops {
			names[i] = o.Name
			docs[i] = o.Name + ": " + o.says()
			confirm = confirm || o.Confirm
		}
		s.Properties[t.by()] = &jsonschema.Schema{Type: "string", Enum: names, Description: "what to do"}
		s.PropertyOrder = append([]string{t.by()}, s.PropertyOrder...)
		s.Required = []string{t.by()}
		desc += " " + strings.ToUpper(t.by()[:1]) + t.by()[1:] + " is one of: " + strings.Join(docs, "; ") + "."
	} else {
		o := t.Ops[0]
		s.Required = append(o.pathArgs(), o.Need...)
		confirm = o.Confirm
		if o.Admin {
			desc += " Admins only."
		}
		if o.Confirm {
			desc += confirmDoc
		}
	}
	if confirm {
		s.Properties["confirmed"] = &jsonschema.Schema{Type: "boolean", Description: "true only after the user read exactly what will happen and agreed"}
		s.PropertyOrder = append(s.PropertyOrder, "confirmed")
	}
	r, err := s.Resolve(nil)
	if err != nil {
		return compiled{}, err
	}
	// Kept encoded: the SDK encodes a schema again for every server it is
	// added to.
	raw, err := json.Marshal(s)
	if err != nil {
		return compiled{}, err
	}
	return compiled{tool: &mcp.Tool{Name: t.Name, Description: desc, Annotations: t.Hints, InputSchema: json.RawMessage(raw)}, schema: r, spec: t}, nil
}

const confirmDoc = " Tell the user exactly what will happen first; it runs only with confirmed: true, after they agreed."

// says is the operation's line in the tool's description.
func (o op) says() string {
	out := o.Doc
	need := append(o.pathArgs(), o.Need...)
	if len(need) > 0 {
		out += " (needs " + strings.Join(need, ", ") + ")"
	}
	if o.Admin {
		out += ", admins only"
	}
	if o.Confirm {
		out += ", needs confirmed: true after the user agreed"
	}
	return out
}

// relax drops the required lists of a schema and everything below it.
func relax(s *jsonschema.Schema) {
	if s == nil {
		return
	}
	s.Required = nil
	for _, p := range s.Properties {
		relax(p)
	}
	relax(s.Items)
	relax(s.AdditionalProperties)
}

// AddREST adds the tools made of REST operations. rest serves the REST
// routes as the caller who resolves: it must know the caller from the
// request's context alone, never from its headers.
func AddREST(s *mcp.Server, who Who, rest http.Handler) {
	t := &tools{who: who}
	for _, c := range compiledREST() {
		s.AddTool(c.tool, func(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			// The reviewer role has no MCP access; everything else is
			// REST's to decide.
			if _, err := t.visitor(ctx, false); err != nil {
				return toolError(err), nil
			}
			res, err := c.call(ctx, rest, req.Params.Arguments)
			if err != nil {
				return toolError(err), nil
			}
			return res, nil
		})
	}
}

func toolError(err error) *mcp.CallToolResult {
	res := &mcp.CallToolResult{}
	res.SetError(err)
	return res
}

func (c compiled) call(ctx context.Context, rest http.Handler, raw json.RawMessage) (*mcp.CallToolResult, error) {
	in, err := c.arguments(raw)
	if err != nil {
		return nil, err
	}
	o, err := c.pick(in)
	if err != nil {
		return nil, err
	}
	if o.Confirm {
		if string(in["confirmed"]) != "true" {
			return nil, errors.New("tell the user exactly what will happen first; call again with confirmed: true only after they agree")
		}
	}
	delete(in, "confirmed")
	req, err := o.request(ctx, rest, in)
	if err != nil {
		return nil, err
	}
	limit := maxAnswer
	if o.File {
		limit = maxFile
	}
	ans := serve(rest, req, limit)
	if ans.overflow {
		return nil, fmt.Errorf("the answer is larger than %d MB; read it over REST with the same token: %s %s", limit>>20, req.Method, req.URL.RequestURI())
	}
	if ans.status < 200 || ans.status > 299 {
		return nil, ans.problem()
	}
	if o.File {
		return ans.file(req.URL.RequestURI()), nil
	}
	return ans.json(o, in)
}

// arguments validates and splits a call's arguments.
func (c compiled) arguments(raw json.RawMessage) (args, error) {
	in := args{}
	if len(raw) == 0 || string(raw) == "null" {
		raw = json.RawMessage("{}")
	}
	var v map[string]any
	if err := json.Unmarshal(raw, &v); err != nil {
		return nil, fmt.Errorf("the arguments are not a JSON object: %w", err)
	}
	if err := c.schema.Validate(v); err != nil {
		return nil, fmt.Errorf("validating \"arguments\": %w", err)
	}
	return in, json.Unmarshal(raw, &in)
}

func (c compiled) pick(in args) (op, error) {
	if len(c.spec.Ops) == 1 {
		return c.spec.Ops[0], nil
	}
	by := c.spec.by()
	name := in.text(by)
	delete(in, by)
	for _, o := range c.spec.Ops {
		if o.Name == name {
			return o, nil
		}
	}
	return op{}, fmt.Errorf("unknown %s %q", by, name)
}

// text is an argument as plain text: a string's value, a number or a
// boolean as written, "" when absent or null.
func (a args) text(name string) string {
	raw := a[name]
	if len(raw) == 0 || string(raw) == "null" {
		return ""
	}
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return s
	}
	return string(raw)
}

// texts is an argument as a list of texts; a single value is a list of one.
func (a args) texts(name string) []string {
	var list []json.RawMessage
	if json.Unmarshal(a[name], &list) != nil {
		if s := a.text(name); s != "" {
			return []string{s}
		}
		return nil
	}
	out := make([]string, len(list))
	for i, raw := range list {
		out[i] = args{"": raw}.text("")
	}
	return out
}

func (o op) pathArgs() []string {
	var out []string
	_, path, _ := strings.Cut(o.Route, " ")
	for _, s := range strings.Split(path, "/") {
		if strings.HasPrefix(s, "{") {
			out = append(out, strings.Trim(s, "{}"))
		}
	}
	return out
}

// request builds the REST request of an operation. Every argument must
// have a place in it, so one the operation does not take is refused instead
// of being dropped.
func (o op) request(ctx context.Context, rest http.Handler, in args) (*http.Request, error) {
	left := args{}
	for k, v := range in {
		left[k] = v
	}
	for _, n := range append(o.pathArgs(), o.Need...) {
		if v := string(in[n]); v == "" || v == "null" || v == `""` || v == "[]" || v == "{}" {
			return nil, errors.New("give " + n)
		}
	}
	if o.Check != nil {
		if err := o.Check(in); err != nil {
			return nil, err
		}
	}
	for _, n := range o.Local {
		delete(left, n)
	}
	path, err := o.path(in, left)
	if err != nil {
		return nil, err
	}
	target := path
	if q := o.query(in, left); len(q) > 0 {
		target += "?" + q.Encode()
	}
	body, contentType, header, err := o.body(ctx, rest, path, left)
	if err != nil {
		return nil, err
	}
	if len(left) > 0 {
		extra := make([]string, 0, len(left))
		for k := range left {
			extra = append(extra, k)
		}
		sort.Strings(extra)
		return nil, fmt.Errorf("%s does not take %s", strings.TrimSpace("this call "+o.Name), strings.Join(extra, ", "))
	}
	method, _, _ := strings.Cut(o.Route, " ")
	req, err := http.NewRequestWithContext(ctx, method, target, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	for k, v := range header {
		req.Header[k] = v
	}
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	return req, nil
}

// path fills the route's path; the arguments it takes leave left.
func (o op) path(in, left args) (string, error) {
	_, route, _ := strings.Cut(o.Route, " ")
	segs := strings.Split(route, "/")
	for i, s := range segs {
		if !strings.HasPrefix(s, "{") {
			continue
		}
		name := strings.Trim(s, "{}")
		v := in.text(name)
		if v == "." || v == ".." {
			return "", fmt.Errorf("%s is not valid", name)
		}
		segs[i] = url.PathEscape(v)
		delete(left, name)
	}
	return restPrefix + strings.Join(segs, "/"), nil
}

func (o op) query(in, left args) url.Values {
	q := url.Values{}
	for _, n := range o.Query {
		name, both := strings.CutSuffix(n, "?")
		if group, ok := strings.CutSuffix(name, ".*"); ok {
			var keys args
			_ = json.Unmarshal(in[group], &keys)
			for k := range keys {
				q[group+"."+k] = keys.texts(k)
			}
			delete(left, group)
			continue
		}
		delete(left, name)
		for _, v := range in.texts(name) {
			switch {
			case v == "true":
				v = "1"
			case v == "false" && both:
				v = "0"
			case v == "false" || v == "":
				continue
			}
			q.Add(name, v)
		}
	}
	return q
}

func (o op) body(ctx context.Context, rest http.Handler, path string, left args) ([]byte, string, http.Header, error) {
	if o.Build != nil {
		return o.Build(left)
	}
	var body json.RawMessage
	switch o.Body {
	case "":
		return nil, "", nil, nil
	case "*":
		raw, err := json.Marshal(left)
		if err != nil {
			return nil, "", nil, err
		}
		body = raw
		clear(left)
	default:
		body = left[o.Body]
		if len(body) == 0 {
			return nil, "", nil, errors.New("give " + o.Body)
		}
		delete(left, o.Body)
	}
	if o.Merge != "" {
		merged, err := o.merge(ctx, rest, path, body)
		if err != nil {
			return nil, "", nil, err
		}
		body = merged
	}
	return body, "application/json", nil, nil
}

// merge lays the fields given over the record as it is now, so a route that
// replaces the whole record does not clear what the caller left out. The
// record read may be a view with derived fields; only those the body can
// hold are kept.
func (o op) merge(ctx context.Context, rest http.Handler, path string, given json.RawMessage) (json.RawMessage, error) {
	from := path
	if o.Merge != "self" {
		from = restPrefix + o.Merge
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, from, nil)
	if err != nil {
		return nil, err
	}
	ans := serve(rest, req, maxAnswer)
	if ans.status != http.StatusOK {
		return nil, ans.problem()
	}
	cur := json.RawMessage(ans.body.Bytes())
	for _, k := range strings.Split(o.MergeAt, ".") {
		if k == "" {
			continue
		}
		var m args
		if err := json.Unmarshal(cur, &m); err != nil {
			return nil, err
		}
		cur = m[k]
	}
	out, over := args{}, args{}
	if len(cur) > 0 {
		if err := json.Unmarshal(cur, &out); err != nil {
			return nil, err
		}
	}
	if err := json.Unmarshal(given, &over); err != nil {
		return nil, err
	}
	known := bodyFields[o.Route]
	for k := range out {
		if !slices.Contains(known, k) {
			delete(out, k)
		}
	}
	for k, v := range over {
		out[k] = v
	}
	return json.Marshal(out)
}

// bodyFields are the fields of the bodies merge completes, by route.
var bodyFields = map[string][]string{
	"PUT /crm/forms/{form}": jsonFields[model.Form](),
	"PUT /crm/settings":     jsonFields[model.CRMSettings](),
	"PUT /crm/lists":        jsonFields[model.Lists](),
}

func jsonFields[T any]() []string {
	var out []string
	for _, f := range reflect.VisibleFields(reflect.TypeFor[T]()) {
		if name, _, _ := strings.Cut(f.Tag.Get("json"), ","); name != "" && name != "-" {
			out = append(out, name)
		}
	}
	return out
}

// answer is a REST answer kept in memory, up to a limit.
type answer struct {
	header   http.Header
	status   int
	body     bytes.Buffer
	limit    int
	overflow bool
}

func (a *answer) Header() http.Header { return a.header }

func (a *answer) WriteHeader(status int) {
	if a.status == 0 {
		a.status = status
	}
}

func (a *answer) Write(b []byte) (int, error) {
	a.WriteHeader(http.StatusOK)
	if a.body.Len()+len(b) > a.limit {
		a.overflow = true
		return 0, io.ErrShortBuffer
	}
	return a.body.Write(b)
}

func serve(h http.Handler, r *http.Request, limit int) *answer {
	a := &answer{header: http.Header{}, limit: limit}
	h.ServeHTTP(a, r)
	if a.status == 0 {
		a.status = http.StatusOK
	}
	return a
}

// problem is a refusal as an error: the sentence, the code and, for an edit
// made on an older version, the record's version and the fields in conflict.
func (a *answer) problem() error {
	var p struct {
		Detail  string   `json:"detail"`
		Code    string   `json:"code"`
		Fields  []string `json:"fields"`
		Version string   `json:"version"`
	}
	if json.Unmarshal(a.body.Bytes(), &p) != nil || p.Detail == "" {
		return fmt.Errorf("the server answered %d", a.status)
	}
	msg := fmt.Sprintf("%s (%d %s)", p.Detail, a.status, p.Code)
	if p.Version != "" {
		msg += fmt.Sprintf("; version now %s, fields in conflict: %s", p.Version, strings.Join(p.Fields, ", "))
	}
	return errors.New(msg)
}

// json is the answer as structured content, which is always an object: a
// list goes under items.
func (a *answer) json(o op, in args) (*mcp.CallToolResult, error) {
	raw := json.RawMessage(bytes.TrimSpace(a.body.Bytes()))
	if len(raw) == 0 {
		raw = json.RawMessage(`{"ok":true}`)
	}
	if o.Shape != nil {
		var v any
		if err := json.Unmarshal(raw, &v); err != nil {
			return nil, err
		}
		v, err := o.Shape(in, v)
		if err != nil {
			return nil, err
		}
		if raw, err = json.Marshal(v); err != nil {
			return nil, err
		}
	}
	if raw[0] != '{' {
		if string(raw) == "null" {
			raw = json.RawMessage("[]")
		}
		raw = slices.Concat(json.RawMessage(`{"items":`), raw, json.RawMessage("}"))
	}
	return &mcp.CallToolResult{StructuredContent: raw, Content: []mcp.Content{&mcp.TextContent{Text: string(raw)}}}, nil
}

// file is the answer as MCP content: a picture, a text, or a blob.
func (a *answer) file(uri string) *mcp.CallToolResult {
	typ, _, err := mime.ParseMediaType(a.header.Get("Content-Type"))
	if err != nil {
		typ = "application/octet-stream"
	}
	name := ""
	if _, p, err := mime.ParseMediaType(a.header.Get("Content-Disposition")); err == nil {
		name = p["filename"]
	}
	if name == "" {
		name = "file"
	}
	data := a.body.Bytes()
	about := &mcp.TextContent{Text: fmt.Sprintf("%s, %s, %d bytes", name, typ, len(data))}
	var c mcp.Content
	switch {
	case typ == "image/png" || typ == "image/jpeg" || typ == "image/gif" || typ == "image/webp":
		c = &mcp.ImageContent{Data: data, MIMEType: typ}
	case strings.HasPrefix(typ, "text/") || typ == "application/json":
		c = &mcp.TextContent{Text: string(data)}
	default:
		c = &mcp.EmbeddedResource{Resource: &mcp.ResourceContents{URI: "aemarket://" + strings.TrimPrefix(uri, "/"), MIMEType: typ, Blob: data}}
	}
	return &mcp.CallToolResult{Content: []mcp.Content{about, c}}
}

// takeFile reads the file an upload carries, as base64 or as plain text.
func takeFile(in args) ([]byte, error) {
	b64, text := in.text("content_base64"), in.text("text")
	delete(in, "content_base64")
	delete(in, "text")
	switch {
	case b64 != "" && text != "":
		return nil, errors.New("give content_base64 or text, not both")
	case b64 != "":
		data, err := base64.StdEncoding.DecodeString(b64)
		if err != nil {
			return nil, errors.New("content_base64 is not base64")
		}
		return data, nil
	case text != "":
		return []byte(text), nil
	}
	return nil, errors.New("give the file in content_base64, or a text file's text")
}

// chunk is one piece of a resumable upload.
func chunk(in args) ([]byte, string, http.Header, error) {
	data, err := takeFile(in)
	if err != nil {
		return nil, "", nil, err
	}
	offset, err1 := strconv.ParseInt(in.text("offset"), 10, 64)
	size, err2 := strconv.ParseInt(in.text("size"), 10, 64)
	if in.text("offset") == "" {
		offset, err1 = 0, nil
	}
	if err1 != nil || err2 != nil {
		return nil, "", nil, errors.New("give the offset of this chunk and the size of the whole file, in bytes")
	}
	delete(in, "offset")
	delete(in, "size")
	h := http.Header{}
	h.Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", offset, offset+int64(len(data))-1, size))
	return data, "application/octet-stream", h, nil
}
