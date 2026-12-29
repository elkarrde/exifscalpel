// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package xmp

import (
	"fmt"
	"strings"
	"testing"
)

// packet wraps property XML in a bare packet, with the namespaces the tests use.
func packet(attrs, body string) string {
	return "<?xpacket begin='\uFEFF' id='W5M0MpCehiHzreSzNTczkc9d'?>" +
		`<x:xmpmeta xmlns:x='adobe:ns:meta/' x:xmptk='Test 1.0'>` +
		`<rdf:RDF xmlns:rdf='http://www.w3.org/1999/02/22-rdf-syntax-ns#'>` +
		`<rdf:Description rdf:about='' xmlns:dc='http://purl.org/dc/elements/1.1/'` +
		` xmlns:xmp='http://ns.adobe.com/xap/1.0/'` +
		` xmlns:xmpMM='http://ns.adobe.com/xap/1.0/mm/'` +
		` xmlns:stEvt='http://ns.adobe.com/xap/1.0/sType/ResourceEvent#'` +
		attrs + `>` + body + `</rdf:Description></rdf:RDF></x:xmpmeta><?xpacket end='w'?>`
}

// dump writes nodes on one line each, so that a whole tree can be compared at once.
func dump(nodes []Node) string {
	var b strings.Builder
	var walk func([]Node, string)
	walk = func(nodes []Node, indent string) {
		for _, n := range nodes {
			name := "-"
			if n.Name != "" {
				name = n.Prefix + ":" + n.Name
			}
			fmt.Fprintf(&b, "%s%s %s", indent, name, n.Kind)
			if n.Kind == Simple {
				fmt.Fprintf(&b, " %q", n.Value)
			}
			if n.Lang != "" {
				fmt.Fprintf(&b, " lang=%s", n.Lang)
			}
			b.WriteString("\n")
			for _, q := range n.Qualifiers {
				fmt.Fprintf(&b, "%s  ? %s:%s %q\n", indent, q.Prefix, q.Name, q.Value)
			}
			walk(n.Children, indent+"  ")
		}
	}
	walk(nodes, "")
	return b.String()
}

func TestReadAll(t *testing.T) {
	tests := []struct{ name, attrs, body, want string }{
		{"attribute and element form, entity, empty value",
			` xmp:CreatorTool='B&amp;W' xmp:Label=''`, `<xmp:Rating> 5</xmp:Rating>`,
			"xmp:CreatorTool simple \"B&W\"\nxmp:Label simple \"\"\nxmp:Rating simple \" 5\"\n"},
		{"arrays",
			``, "<dc:subject>\n<rdf:Bag>\n<rdf:li>film:name=Mono</rdf:li>\n<rdf:li>Verona</rdf:li></rdf:Bag></dc:subject>" +
				`<dc:creator><rdf:Seq><rdf:li>A</rdf:li></rdf:Seq></dc:creator><dc:type><rdf:Bag/></dc:type>`,
			"dc:subject bag\n  - simple \"film:name=Mono\"\n  - simple \"Verona\"\ndc:creator seq\n  - simple \"A\"\ndc:type bag\n"},
		{"language alternatives",
			``, `<dc:title><rdf:Alt><rdf:li xml:lang='x-default'>Bridge</rdf:li><rdf:li xml:lang='hr'>Most</rdf:li></rdf:Alt></dc:title>`,
			"dc:title alt\n  - simple \"Bridge\" lang=x-default\n  - simple \"Most\" lang=hr\n"},
		{"history: attribute form, parseType and nested Description",
			``, `<xmpMM:History><rdf:Seq>` +
				`<rdf:li stEvt:action='saved' stEvt:softwareAgent='PS'/>` +
				`<rdf:li rdf:parseType='Resource'><stEvt:action>converted</stEvt:action></rdf:li>` +
				`<rdf:li><rdf:Description stEvt:action='derived'><stEvt:changed>/</stEvt:changed></rdf:Description></rdf:li>` +
				`</rdf:Seq></xmpMM:History>`,
			"xmpMM:History seq\n" +
				"  - struct\n    stEvt:action simple \"saved\"\n    stEvt:softwareAgent simple \"PS\"\n" +
				"  - struct\n    stEvt:action simple \"converted\"\n" +
				"  - struct\n    stEvt:action simple \"derived\"\n    stEvt:changed simple \"/\"\n"},
		{"URI value and general qualifier",
			``, `<xmp:BaseURL rdf:resource='https://example.org/'/>` +
				`<xmp:Identifier rdf:parseType='Resource'><rdf:value>42</rdf:value><xmp:Scheme>ISBN</xmp:Scheme></xmp:Identifier>`,
			"xmp:BaseURL simple \"https://example.org/\"\nxmp:Identifier simple \"42\"\n  ? xmp:Scheme \"ISBN\"\n"},
		{"duplicates are both listed",
			` xmp:Rating='1'`, `<xmp:Rating>2</xmp:Rating>`,
			"xmp:Rating simple \"1\"\nxmp:Rating simple \"2\"\n"},
		{"stray attributes beside a wrapped value (invalid RDF) are kept",
			``, `<dc:subject xmp:Label='x'><rdf:Bag><rdf:li>a</rdf:li></rdf:Bag></dc:subject>` +
				`<dc:source xmp:Label='y'><rdf:Description xmp:Rating='1'/></dc:source>`,
			"dc:subject bag\n  ? xmp:Label \"x\"\n  - simple \"a\"\n" +
				"dc:source struct\n  ? xmp:Label \"y\"\n  xmp:Rating simple \"1\"\n"},
		{"attributes beside a text value",
			``, `<xmp:Label xmp:Scheme='s'>Red</xmp:Label>`,
			"xmp:Label simple \"Red\"\n  ? xmp:Scheme \"s\"\n"},
		{"attribute without a namespace",
			` Rating='3'`, ``,
			":Rating simple \"3\"\n"},
		{"empty struct",
			``, `<xmpMM:DerivedFrom rdf:parseType='Resource'/>`,
			"xmpMM:DerivedFrom struct\n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			bare := packet(tt.attrs, tt.body)
			for form, data := range map[string]string{
				"bare":            bare,
				"JPEG payload":    string(xmpSig) + bare,
				"BOM":             "\uFEFF" + bare,
				"trailing zeroes": bare + "\x00\x00",
			} {
				p, err := ReadAll([]byte(data))
				if err != nil {
					t.Fatalf("%s: %v", form, err)
				}
				if got := dump(p.Properties); got != tt.want {
					t.Errorf("%s: got\n%swant\n%s", form, got, tt.want)
				}
				if p.Toolkit != "Test 1.0" {
					t.Errorf("%s: toolkit %q", form, p.Toolkit)
				}
			}
		})
	}
}

func TestReadAllNamespace(t *testing.T) {
	// The URI identifies the property, whatever prefix the file binds to it.
	data := strings.NewReplacer("xmlns:xmp=", "xmlns:foo=", " xmp:", " foo:").Replace(packet(` xmp:Rating='5'`, ""))
	p, err := ReadAll([]byte(data))
	if err != nil || len(p.Properties) != 1 {
		t.Fatalf("got %v, %v", p.Properties, err)
	}
	if n := p.Properties[0]; n.Property != (Property{nsXMP, "Rating"}) || n.Prefix != "foo" {
		t.Errorf("got %+v", n)
	}
}

// Damage is reported, and what could be read is still returned.
func TestReadAllDamaged(t *testing.T) {
	whole := packet(` xmp:Rating='5'`, `<xmp:Label>Red</xmp:Label><xmp:Nickname>Bob</xmp:Nickname>`)
	tests := []struct{ name, data, want string }{
		{"cut in a value", whole[:strings.Index(whole, "ob</xmp:Nick")],
			"xmp:Rating simple \"5\"\nxmp:Label simple \"Red\"\nxmp:Nickname simple \"B\"\n"},
		{"wrong end tag", strings.Replace(whole, "</xmp:Label>", "", 1),
			"xmp:Rating simple \"5\"\nxmp:Label struct\n  xmp:Nickname simple \"Bob\"\n"},
		{"unknown entity", strings.Replace(whole, "Red", "R&foo;d", 1),
			"xmp:Rating simple \"5\"\nxmp:Label simple \"R&foo;d\"\nxmp:Nickname simple \"Bob\"\n"},
		{"stray text in a struct", packet("", `<xmp:Label>Red<xmp:Rating>5</xmp:Rating></xmp:Label>`),
			"xmp:Label struct\n  xmp:Rating simple \"5\"\n"},
		{"stray text in an array", packet("", `<dc:subject><rdf:Bag>x<rdf:li>a</rdf:li></rdf:Bag></dc:subject>`),
			"dc:subject bag\n  - simple \"a\"\n"},
		{"no RDF", "<x/>", ""},
		{"not XML", "\x00\x01\x02", ""},
		{"empty", "", ""},
		{"signature only", string(xmpSig), ""},
		{"nested too deep", packet("", strings.Repeat("<dc:a>", 100000)), ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p, err := ReadAll([]byte(tt.data))
			if err == nil {
				t.Error("damage not reported")
			}
			if p == nil {
				t.Fatal("nil Packet")
			}
			if tt.name == "nested too deep" {
				return
			}
			if got := dump(p.Properties); got != tt.want {
				t.Errorf("got\n%swant\n%s", got, tt.want)
			}
		})
	}
}

func FuzzReadAll(f *testing.F) {
	f.Add([]byte(packet(` xmp:Rating='5'`, `<dc:subject><rdf:Bag><rdf:li>a</rdf:li></rdf:Bag></dc:subject>`)))
	f.Add([]byte(packet("", `<xmpMM:History><rdf:Seq><rdf:li stEvt:action='saved'/></rdf:Seq></xmpMM:History>`)))
	f.Add(analogExifPayload())
	f.Fuzz(func(t *testing.T, data []byte) {
		p, _ := ReadAll(data)
		if p == nil {
			t.Fatal("nil Packet")
		}
		dump(p.Properties)
	})
}
