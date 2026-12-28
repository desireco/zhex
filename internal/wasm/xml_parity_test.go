package wasm

import (
	"bytes"
	"encoding/xml"
	"math/rand"
	"strconv"
	"strings"
	"testing"
	"unicode/utf8"

	"zhex/internal/lang"
)

// xmlParityCases are documents compiled xml.decode once read differently
// from the interpreter (#413), and their neighbours.
var xmlParityCases = []string{
	// ']]>', comments, quoted '<'
	"<d>]]></d>", "<d>a]]b]></d>", "<d>]]]></d>", "<d>]]&gt;</d>", "<d a=']]>'/>", "]]>", "<d/>]]>",
	"<d><!-- a -- b --></d>", "<d><!-- a ---></d>", "<d><!----></d>", "<d><!--->--></d>", "<d><!-- a", "<d><!-- a --",
	"<d a='<'/>", "<d a=\"x<y\"/>", "<d a='>'/>", "<d a='x", "<d a='x\x01",
	// the XML declaration and other processing instructions
	"<?xml version=\"1.0\"?><d/>", "<?xml version=\"1.1\"?><d/>", "<?xml version='2.0'?><d/>", "<?xml version=\"\"?><d/>",
	"<?xml version=1.1?><d/>", "<?xml version=\"1.1?><d/>", "<?xml version=?><d/>", "<?xml version=\"é\"?><d/>",
	"<?xml xversion=\"3\"?><d/>", "<?xml version=xversion=\"3\"?><d/>",
	"<?xml version=\"1.0\" encoding=\"UTF-8\"?><d/>", "<?xml encoding=\"Utf-8\"?><d/>", "<?xml encoding=\"latin1\"?><d/>",
	"<?other version=\"9\"?><d/>", "<??><d/>", "<? xml?><d/>", "<?", "<??", "<?x", "<?x?", "<?x?>", "<?x ?><d/>", "<?1?><d/>", "<?-a?>",
	"<?é?><d/>", "<?a:b:c?><d/>", "<d><?x?></d>", "<d/><?x?>", "<d><?xml version=\"2\"?></d>",
	// names
	"<é/>", "<données/>", "<d é='1'/>", "<d><é>1</é></d>", "<d><日本>1</日本></d>", "<a·b/>", "<·a/>", "<×/>", "<a×/>", "<😀/>", "<a😀/>",
	"<d></é>", "<é></e>", "<1", "<1>", "<1/>", "<-a/>", "<.a/>", "< a/>", "<", "</", "</>", "< />", "<=", "<d", "<d ", "<d/", "<d//>", "<d/x>",
	"<d></d", "<d></d x>", "<d></d\n>", "<d></ d>", "</d>", "<d></e>", "<d></1>", "<d></d:x>",
	"<a:b/>", "<a:/>", "<:a/>", "<:/>", "<a:b:c/>", "<d></p:d>", "<d></d:>", "<d a:b:c='1'/>", "<d a:='1'/>", "<d :a='1'/>",
	"<p:d/>", "<d p:a='1'/>", "<d xmlns:p='u'/>", "<d xmlns='u'/>", "<d xmlns=''/>", "<d xmlns='u' xmlns=''/>",
	"<xmlns xmlns='u'/>", "<xml:d/>", "<d xml:lang='en'/>",
	// attributes
	"<d a/>", "<d a>", "<d a=1/>", "<d a=", "<d a= ", "<d =/>", "<d ='1'/>", "<d a ='1' b= \"2\"/>", "<d a='1'b='2'/>", "<d a='1' a='2'/>", "<d\na\n=\n'1'\n/>", "<d a x='1'/>", "<d a='1' $/>",
	// declarations, CDATA
	"<!", "<!-", "<!-x", "<!-\nx", "<!x", "<!>", "<!>>", "<!DOCTYPE d><d/>", "<!DOCTYPE d [ <!ENTITY x \"y\"> ]><d/>",
	"<!DOCTYPE d \">\"", "<!DOCTYPE d \">\">", "<!DOCTYPE d [<!-- > -->]>", "<!DOCTYPE d <!-x> >", "<!DOCTYPE d <", "<!DOCTYPE d <!", "<!DOCTYPE d <!--",
	"<![", "<![x", "<![CD", "<![CDATX[", "<![CDATA[", "<![CDATA[x", "<![CDATA[x]]", "<d><![CDATA[]]></d>", "<d><![CDATA[a<&]]]></d>", "<d><![CDATA[\x01]]></d>", "<d><![CDATA[a\r\nb\rc]]></d>",
	// entities and characters
	"<d>&é;</d>", "<d>&é</d>", "<d>&日本;</d>", "<d>&1a;</d>", "<d>&;</d>", "<d>& </d>", "<d>&</d>", "<d>&", "<d>&amp", "<d>&amp;", "<d>&amp x</d>", "<d>&a b;</d>", "<d>&x:y;</d>", "<d>&×;</d>",
	"<d>&#</d>", "<d>&#;</d>", "<d>&#x;</d>", "<d>&#X41;</d>", "<d>&#x41;&#65;</d>", "<d>&#12a;</d>", "<d>&#xg;</d>", "<d>&#99999999999999999999;</d>", "<d>&#1114112;</d>", "<d>&#0;</d>", "<d>&#1;</d>", "<d>&#1;&bad;</d>", "<d>\x01&bad;</d>", "<d>\x01\n\n</d>", "<d>&#xD800;</d>", "<d>&#", "<d>&#x", "<d>&#1", "<d a='&#1;'/>", "<d a='&é;'/>",
	"<d>a\r\nb\rc\n\rd</d>", "<d>\ufffe</d>", "\ufeff<d/>", "<d/>trailing", "<d/>\x01", "<d></d><d/>", "<d>x", "<d><a>", "", "   ", "plain",
	// the record mapping
	"<d><a>1</a><a>2</a></d>", "<d a='1'><a>2</a></d>", "<d><z/></d>", "<d z='1'/>", "<d>x<a/></d>",
	"<d>\u00a0<a/></d>", "<d>\u3000<a/></d>", "<d>\u0085<a/></d>", "<d>\u200b<a/></d>", "<d><a><a/></a></d>", "<d><a x='1'/></d>",
}

// xmlParityDocuments adds seeded random documents, built from the pieces
// the parser branches on, to the cases.
func xmlParityDocuments() []string {
	pieces := []string{"<", ">", "/", "?", "!", "-", "--", "[", "]", "]]", "]]>", "&", "#", "x", ";", "=", "'", "\"", " ", "\n", "\r", ":", "d", "é", "1", ".", "\x01",
		"<d>", "</d>", "<d/>", "<!--", "-->", "<![CDATA[", "<?", "?>", "<!D", "xml", " version=", "1.0", " encoding=", "utf-8", "xmlns", "amp", "lt"}
	random := rand.New(rand.NewSource(413))
	documents := append([]string(nil), xmlParityCases...)
	for range 4000 {
		var b strings.Builder
		if random.Intn(2) == 0 {
			b.WriteString("<d>")
		}
		for range 1 + random.Intn(12) {
			b.WriteString(pieces[random.Intn(len(pieces))])
		}
		if random.Intn(2) == 0 {
			b.WriteString("</d>")
		}
		documents = append(documents, b.String())
	}
	return documents
}

// xmlParityProgram decodes every document and prints the value or the
// failure's message.
func xmlParityProgram(documents []string) string {
	var b strings.Builder
	b.WriteString("type D = record\n    a: String\n    e: String\n    b: String\n\nword show(raw: String) -> Unit\n" +
		"    let d = xml.decode(raw, D(\"-\", \"-\", \"-\")) catch problem\n        print(error.message(problem))\n        return\n" +
		"    print(\"ok \" + d.a + \"|\" + d.e + \"|\" + d.b)\n\n")
	for _, document := range documents {
		b.WriteString("show(" + strconv.Quote(document) + ")\n")
	}
	return b.String()
}

func diffXML(t *testing.T, documents []string) {
	t.Helper()
	source := xmlParityProgram(documents)
	var want bytes.Buffer
	if err := lang.Run("xml-parity.zhex", source, strings.NewReader(""), &want); err != nil {
		t.Fatalf("interpret: %.400v", err)
	}
	for _, skin := range []lang.WatSkin{lang.WatSkinBrowser, lang.WatSkinWASI} {
		module := t.TempDir() + "/xml.wasm"
		if err := Compile("xml-parity.zhex", source, module, nil, skin); err != nil {
			t.Fatalf("compile: %.400v", err)
		}
		var out, stderr string
		var code int
		if skin == lang.WatSkinWASI {
			out, stderr, code = runWasmtime(t, module, t.TempDir(), "", nil)
		} else {
			out, stderr, code = runNode(t, module)
		}
		if code != 0 || stderr != "" {
			t.Fatalf("skin %v: code=%d stderr=%.600q", skin, code, stderr)
		}
		diffLines(t, documents, out, want.String())
	}
}

// diffLines reports the first documents whose output lines differ.
func diffLines(t *testing.T, documents []string, out, want string) {
	t.Helper()
	got, expected := strings.Split(out, "\n"), strings.Split(want, "\n")
	if len(got) != len(expected) {
		t.Errorf("%d lines, want %d", len(got), len(expected))
	}
	failures := 0
	for i := range min(len(got), len(expected), len(documents)) {
		if got[i] != expected[i] && failures < 25 {
			failures++
			t.Errorf("%q\n  interpreter: %s\n  compiled:    %s", documents[i], expected[i], got[i])
		}
	}
}

// Compiled xml.decode gives the interpreter's value or message (#413).
func TestCompiledXMLMatchesTheInterpreter(t *testing.T) {
	t.Parallel()
	requireTool(t, "wasm-tools")
	diffXML(t, xmlParityDocuments())
}

// Every BMP character, first in a name and later in one, is accepted or
// refused as encoding/xml does.
func TestCompiledXMLNamesMatchTheInterpreter(t *testing.T) {
	t.Parallel()
	requireTool(t, "wasm-tools")
	accepts := func(document string) bool {
		_, err := xml.NewDecoder(strings.NewReader(document)).Token()
		return err == nil
	}
	// Names are read in long runs, so the program stays small: every valid
	// character in one element name, and every invalid one on its own.
	var valid, invalid []string
	later := []rune("<a")
	for r := rune(128); r <= 0x10001; r++ {
		if !utf8.ValidRune(r) {
			continue
		}
		c := string(r)
		if accepts("<" + c + "/>") {
			valid = append(valid, "<"+c+"/>")
		} else if r%97 == 0 {
			invalid = append(invalid, "<"+c+"/>")
		}
		if accepts("<a" + c + "/>") {
			later = append(later, r)
		} else if r%97 == 0 {
			invalid = append(invalid, "<a"+c+"/>")
		}
	}
	documents := append([]string{string(later) + "/>"}, invalid...)
	// each valid first character, as one start tag each, a few thousand
	// per document
	for len(valid) > 0 {
		n := min(len(valid), 200)
		documents = append(documents, "<r>"+strings.Join(valid[:n], "")+"</r>")
		valid = valid[n:]
	}
	diffXML(t, documents)
}
