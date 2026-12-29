package main

import (
	"bytes"
	"encoding/base64"
	"encoding/hex"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

const (
	soapNS        = "http://schemas.xmlsoap.org/soap/envelope/"
	soapEncNS     = "http://schemas.xmlsoap.org/soap/encoding/"
	xsiNS         = "http://www.w3.org/2001/XMLSchema-instance"
	xsdNS         = "http://www.w3.org/2001/XMLSchema"
	maxCWMPBody   = 1 << 20
	maxCWMPParams = 4096
	maxCWMPName   = 1024
	maxCWMPValue  = 8192
)

var errInvalidIdentity = errors.New("invalid DeviceId")

type cwmpParam struct{ Name, Value, Type string }
type cwmpInform struct {
	ID, Namespace, Device string
	Values                []cwmpParam
	Bytes                 int
}
type xmlNode struct {
	name     xml.Name
	attrs    []xml.Attr
	parent   *xmlNode
	children []*xmlNode
	text     strings.Builder
}

func (n *xmlNode) attr(space, local string) string {
	for _, a := range n.attrs {
		if a.Name.Space == space && a.Name.Local == local {
			return a.Value
		}
	}
	return ""
}
func (n *xmlNode) namespace(prefix string) string {
	for cur := n; cur != nil; cur = cur.parent {
		for _, a := range cur.attrs {
			if prefix != "" && a.Name.Space == "xmlns" && a.Name.Local == prefix {
				return a.Value
			}
			if prefix == "" && a.Name.Space == "" && a.Name.Local == "xmlns" {
				return a.Value
			}
		}
	}
	return ""
}
func (n *xmlNode) qname(q string) (string, string, bool) {
	p, l, has := strings.Cut(strings.TrimSpace(q), ":")
	if !has {
		l = p
		p = ""
	}
	if l == "" || strings.Contains(l, ":") {
		return "", "", false
	}
	ns := n.namespace(p)
	return ns, l, ns != ""
}
func (n *xmlNode) leaf() (string, error) {
	if len(n.children) != 0 {
		return "", errors.New("nested text element")
	}
	return n.text.String(), nil
}
func (n *xmlNode) child(space, local string) (*xmlNode, error) {
	var result *xmlNode
	for _, c := range n.children {
		if c.name.Local == local && (c.name.Space == space || (space != "" && c.name.Space == "")) {
			if result != nil {
				return nil, errors.New("duplicate element")
			}
			result = c
		}
	}
	if result == nil {
		return nil, errors.New("missing " + local)
	}
	return result, nil
}
func (n *xmlNode) textChild(space, local string) (string, error) {
	c, e := n.child(space, local)
	if e != nil {
		return "", e
	}
	return c.leaf()
}
func parseXMLTree(body []byte) (*xmlNode, error) {
	if len(body) > maxCWMPBody {
		return nil, errors.New("SOAP message too large")
	}
	d := xml.NewDecoder(bytes.NewReader(body))
	d.Strict = true
	var root, cur *xmlNode
	depth, count := 0, 0
	for {
		token, e := d.Token()
		if e == io.EOF {
			break
		}
		if e != nil {
			return nil, e
		}
		count++
		if count > 70000 {
			return nil, errors.New("too many XML tokens")
		}
		switch t := token.(type) {
		case xml.StartElement:
			depth++
			if depth > 16 || len(t.Attr) > 32 {
				return nil, errors.New("XML limits")
			}
			node := &xmlNode{name: t.Name, attrs: t.Attr, parent: cur}
			// Reject duplicate expanded attribute names (encoding/xml may accept them).
			seen := make(map[xml.Name]bool, len(t.Attr))
			for _, a := range t.Attr {
				if seen[a.Name] {
					return nil, errors.New("duplicate XML attribute")
				}
				seen[a.Name] = true
			}
			if cur == nil {
				if root != nil {
					return nil, errors.New("multiple roots")
				}
				root = node
			} else {
				cur.children = append(cur.children, node)
			}
			cur = node
		case xml.EndElement:
			depth--
			if cur == nil {
				return nil, errors.New("unbalanced XML")
			}
			if len(cur.children) > 0 && strings.TrimSpace(cur.text.String()) != "" {
				return nil, errors.New("unexpected mixed XML text")
			}
			cur = cur.parent
		case xml.CharData:
			if cur == nil {
				if strings.TrimSpace(string(t)) != "" {
					return nil, errors.New("text outside XML root")
				}
			} else {
				if cur.text.Len()+len(t) > maxCWMPValue+maxCWMPName {
					return nil, errors.New("XML text too long")
				}
				cur.text.Write(t)
			}
		case xml.Directive:
			return nil, errors.New("XML directives not allowed")
		case xml.ProcInst:
			if t.Target != "xml" || root != nil {
				return nil, errors.New("unexpected processing instruction")
			}
		}
	}
	if root == nil || cur != nil || depth != 0 {
		return nil, errors.New("incomplete XML")
	}
	return root, nil
}
func cwmpNamespace(ns string) bool {
	switch ns {
	case "urn:dslforum-org:cwmp-1-0", "urn:dslforum-org:cwmp-1-1", "urn:dslforum-org:cwmp-1-2", "urn:dslforum-org:cwmp-1-3", "urn:dslforum-org:cwmp-1-4":
		return true
	}
	return false
}
func safeCWMPText(s string, max int) bool {
	if len(s) > max || !utf8.ValidString(s) {
		return false
	}
	for _, r := range s {
		if unicode.IsControl(r) {
			return false
		}
	}
	return true
}
func validCWMPPath(s string) bool {
	if !safeCWMPText(s, maxCWMPName) || !(strings.HasPrefix(s, "Device.") || strings.HasPrefix(s, "InternetGatewayDevice.")) {
		return false
	}
	for _, part := range strings.Split(s, ".") {
		if part == "" {
			return false
		}
		for _, r := range part {
			if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '_' || r == '-') {
				return false
			}
		}
	}
	return true
}
func deviceComponent(s string) string { return strings.ReplaceAll(url.QueryEscape(s), "-", "%2D") }
func parseDeviceID(n *xmlNode, ns string) (string, error) {
	manufacturer, e := n.textChild(ns, "Manufacturer")
	if e != nil || !safeCWMPText(manufacturer, 64) || manufacturer == "" {
		return "", errInvalidIdentity
	}
	oui, e := n.textChild(ns, "OUI")
	if e != nil || len(oui) != 6 {
		return "", errInvalidIdentity
	}
	if _, e = hex.DecodeString(oui); e != nil {
		return "", errInvalidIdentity
	}
	product, e := n.textChild(ns, "ProductClass")
	if e != nil || !safeCWMPText(product, 64) {
		return "", errInvalidIdentity
	}
	serial, e := n.textChild(ns, "SerialNumber")
	if e != nil || serial == "" || !safeCWMPText(serial, 64) {
		return "", errInvalidIdentity
	}
	// Escaping separators avoids collisions for real non-hex serials/product classes.
	return strings.ToUpper(oui) + "-" + deviceComponent(product) + "-" + deviceComponent(serial), nil
}
func parseArray(n *xmlNode, wantNS, wantType string, size int) error {
	raw := n.attr(soapEncNS, "arrayType")
	if raw == "" {
		return nil
	}
	q, tail, ok := strings.Cut(raw, "[")
	if !ok || !strings.HasSuffix(tail, "]") {
		return errors.New("invalid SOAP array")
	}
	ns, typ, ok := n.qname(q)
	count, e := strconv.Atoi(strings.TrimSuffix(tail, "]"))
	if !ok || ns != wantNS || typ != wantType || e != nil || count != size {
		return errors.New("SOAP array type/count mismatch")
	}
	return nil
}
func parseCWMPValue(n *xmlNode) (string, string, error) {
	raw, e := n.leaf()
	if e != nil || len(raw) > maxCWMPValue || !utf8.ValidString(raw) {
		return "", "", errors.New("invalid parameter value")
	}
	for _, r := range raw {
		if unicode.IsControl(r) && r != '\t' && r != '\r' && r != '\n' {
			return "", "", errors.New("invalid value text")
		}
	}
	ns, typ, ok := n.qname(n.attr(xsiNS, "type"))
	if !ok || ns != xsdNS {
		return "", "", errors.New("missing/invalid xsi:type")
	}
	lex := strings.TrimSpace(raw)
	switch typ {
	case "string": // Preserve exact whitespace.
	case "boolean":
		if lex != "true" && lex != "false" && lex != "0" && lex != "1" {
			return "", "", errors.New("invalid boolean")
		}
	case "int", "long", "short", "byte":
		bits := map[string]int{"int": 32, "long": 64, "short": 16, "byte": 8}[typ]
		if _, e = strconv.ParseInt(lex, 10, bits); e != nil {
			return "", "", errors.New("invalid signed integer")
		}
	case "unsignedInt", "unsignedLong", "unsignedShort", "unsignedByte":
		bits := map[string]int{"unsignedInt": 32, "unsignedLong": 64, "unsignedShort": 16, "unsignedByte": 8}[typ]
		// XML Schema permits +; reject negatives and overflow.
		if _, e = strconv.ParseUint(strings.TrimPrefix(lex, "+"), 10, bits); e != nil {
			return "", "", errors.New("invalid unsigned integer")
		}
	case "dateTime":
		if _, e = time.Parse(time.RFC3339Nano, lex); e != nil {
			return "", "", errors.New("invalid dateTime")
		}
	case "base64Binary":
		b := strings.Map(func(r rune) rune {
			if r == ' ' || r == '\t' || r == '\n' || r == '\r' {
				return -1
			}
			return r
		}, raw)
		if _, e = base64.StdEncoding.Strict().DecodeString(b); e != nil {
			return "", "", errors.New("invalid base64Binary")
		}
	case "hexBinary":
		if _, e = hex.DecodeString(lex); e != nil {
			return "", "", errors.New("invalid hexBinary")
		}
	default:
		return "", "", errors.New("unsupported xsi:type")
	}
	return raw, typ, nil
}
func parseCWMPInform(body []byte) (cwmpInform, error) {
	out := cwmpInform{}
	root, e := parseXMLTree(body)
	if e != nil {
		return out, e
	}
	if root.name != (xml.Name{Space: soapNS, Local: "Envelope"}) {
		return out, errors.New("invalid SOAP envelope namespace")
	}
	var hdr, soapBody *xmlNode
	for _, c := range root.children {
		if c.name == (xml.Name{Space: soapNS, Local: "Header"}) && hdr == nil {
			hdr = c
		} else if c.name == (xml.Name{Space: soapNS, Local: "Body"}) && soapBody == nil {
			soapBody = c
		} else {
			return out, errors.New("invalid SOAP envelope children")
		}
	}
	if hdr == nil || soapBody == nil || len(soapBody.children) != 1 {
		return out, errors.New("missing/invalid SOAP header/body")
	}
	inform := soapBody.children[0]
	if inform.name.Local != "Inform" || !cwmpNamespace(inform.name.Space) {
		return out, errors.New("unsupported CWMP RPC")
	}
	ns := inform.name.Space
	out.Namespace = ns
	for _, c := range hdr.children {
		if c.name == (xml.Name{Space: ns, Local: "ID"}) {
			if out.ID != "" {
				return out, errors.New("duplicate SOAP ID")
			}
			out.ID, e = c.leaf()
			if e != nil || out.ID == "" || !safeCWMPText(out.ID, 128) {
				return out, errors.New("invalid SOAP ID")
			}
			if mu := c.attr(soapNS, "mustUnderstand"); mu != "" && mu != "0" && mu != "1" {
				return out, errors.New("invalid mustUnderstand")
			}
		} else if mu := c.attr(soapNS, "mustUnderstand"); mu == "1" {
			return out, errors.New("unsupported mandatory SOAP header")
		}
	}
	if out.ID == "" {
		return out, errors.New("missing SOAP ID")
	}
	id, e := inform.child(ns, "DeviceId")
	if e != nil {
		return out, errInvalidIdentity
	}
	out.Device, e = parseDeviceID(id, ns)
	if e != nil {
		return out, e
	}
	// Required Inform elements. Event only models the initial session trigger;
	// dispatching and deduplicating event codes are outside this milestone.
	events, e := inform.child(ns, "Event")
	if e != nil || len(events.children) == 0 || len(events.children) > 64 {
		return out, errors.New("invalid Event list")
	}
	if e = parseArray(events, ns, "EventStruct", len(events.children)); e != nil {
		return out, e
	}
	for _, ev := range events.children {
		if ev.name.Local != "EventStruct" || (ev.name.Space != "" && ev.name.Space != ns) {
			return out, errors.New("invalid EventStruct")
		}
		code, e := ev.textChild(ns, "EventCode")
		if e != nil || code == "" || !safeCWMPText(code, 64) {
			return out, errors.New("invalid EventCode")
		}
		key, e := ev.textChild(ns, "CommandKey")
		if e != nil || !safeCWMPText(key, 32) {
			return out, errors.New("invalid CommandKey")
		}
	}
	maxEnv, e := inform.textChild(ns, "MaxEnvelopes")
	if e != nil || strings.TrimSpace(maxEnv) != "1" {
		return out, errors.New("MaxEnvelopes must be 1")
	}
	ct, e := inform.textChild(ns, "CurrentTime")
	if e != nil {
		return out, e
	}
	if _, e = time.Parse(time.RFC3339Nano, strings.TrimSpace(ct)); e != nil {
		return out, errors.New("invalid CurrentTime")
	}
	retry, e := inform.textChild(ns, "RetryCount")
	if e != nil {
		return out, e
	}
	if _, e = strconv.ParseUint(strings.TrimSpace(retry), 10, 32); e != nil {
		return out, errors.New("invalid RetryCount")
	}
	list, e := inform.child(ns, "ParameterList")
	if e != nil || len(list.children) > maxCWMPParams {
		return out, errors.New("invalid ParameterList")
	}
	if e = parseArray(list, ns, "ParameterValueStruct", len(list.children)); e != nil {
		return out, e
	}
	seen := make(map[string]bool, len(list.children))
	for _, param := range list.children {
		if param.name.Local != "ParameterValueStruct" || (param.name.Space != "" && param.name.Space != ns) {
			return out, errors.New("invalid ParameterValueStruct")
		}
		name, e := param.textChild(ns, "Name")
		if e != nil || !validCWMPPath(name) || seen[name] {
			return out, errors.New("invalid or duplicate parameter path")
		}
		val, e := param.child(ns, "Value")
		if e != nil {
			return out, e
		}
		value, typ, e := parseCWMPValue(val)
		if e != nil {
			return out, e
		}
		seen[name] = true
		out.Values = append(out.Values, cwmpParam{Name: name, Value: value, Type: typ})
		out.Bytes += len(name) + len(value) + len(typ) + 96
	}
	out.Bytes += len(out.ID) + len(out.Device) + len(out.Namespace) + 512
	return out, nil
}
func informResponse(inform cwmpInform) []byte {
	var b bytes.Buffer
	fmt.Fprintf(&b, "<?xml version=\"1.0\" encoding=\"UTF-8\"?><soap:Envelope xmlns:soap=\"%s\" xmlns:cwmp=\"%s\"><soap:Header><cwmp:ID soap:mustUnderstand=\"1\">", soapNS, inform.Namespace)
	_ = xml.EscapeText(&b, []byte(inform.ID))
	b.WriteString("</cwmp:ID></soap:Header><soap:Body><cwmp:InformResponse><MaxEnvelopes>1</MaxEnvelopes></cwmp:InformResponse></soap:Body></soap:Envelope>")
	return b.Bytes()
}
