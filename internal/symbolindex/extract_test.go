package symbolindex

import (
	"strings"
	"testing"
)

func TestExtractCSharpGenericConstraints(t *testing.T) {
	src := "class Container<T, U> where T : class where U : class {}\n" +
		"class Host { void M<T>() where T : class {} }\n"
	records := ExtractCSharp("test.cs", []byte(src))
	var names []string
	for _, r := range records {
		names = append(names, r.Name)
		if r.Name == "where" {
			t.Fatalf("constraint keyword emitted as a declaration: %+v", records)
		}
	}
	for _, want := range []string{"Container", "Host", "M"} {
		found := false
		for _, r := range records {
			if r.Name == want {
				found = true
			}
		}
		if !found {
			t.Fatalf("records %v missing %q", names, want)
		}
	}
}

func TestExtractCSharpNestedInterpolationString(t *testing.T) {
	src := "class Holder {\n" +
		"    string S = $\"value {\"class Ghost {}\"} end\";\n" +
		"    string V = $@\"text {\"class Phantom {}\"} done\";\n" +
		"}\n" +
		"class Target {}\n"
	records := ExtractCSharp("test.cs", []byte(src))
	for _, r := range records {
		if r.Name == "Ghost" || r.Name == "Phantom" {
			t.Fatalf("declaration inside nested interpolation string extracted: %+v", records)
		}
	}
	found := map[string]bool{}
	for _, r := range records {
		found[r.Name] = true
	}
	if !found["Holder"] || !found["Target"] {
		t.Fatalf("records %v missing Holder/Target after nested interpolation", records)
	}
}

func TestExtractCSharpCombiningMarkIdentifier(t *testing.T) {
	name := "Cafe\u0301"
	records := ExtractCSharp("test.cs", []byte("class "+name+" {}\n"))
	for _, r := range records {
		if r.Name == name {
			if r.EndCol-r.Col != 5 {
				t.Fatalf("span for %q = %d..%d UTF-16 units, want width 5", name, r.Col, r.EndCol)
			}
			return
		}
	}
	t.Fatalf("records %+v missing complete combining-mark name %q", records, name)
}

func TestExtractCSharpVerbatimNotRawString(t *testing.T) {
	src := "class Holder {\n" +
		"    string A = @\"\"\"class Ghost {}\";\n" +
		"    string B = @$\"\"\"class Phantom {} {1}\";\n" +
		"    string C = $@\"\"\"class Specter {} {1}\";\n" +
		"    string D = $\"\"\"class RawGhost {1} \"\"\";\n" +
		"}\n" +
		"class Target {}\n"
	records := ExtractCSharp("test.cs", []byte(src))
	for _, r := range records {
		if r.Name == "Ghost" || r.Name == "Phantom" || r.Name == "Specter" || r.Name == "RawGhost" {
			t.Fatalf("declaration inside string extracted: %+v", records)
		}
	}
	found := map[string]bool{}
	for _, r := range records {
		found[r.Name] = true
	}
	if !found["Holder"] || !found["Target"] {
		t.Fatalf("records %+v missing Holder/Target after verbatim strings starting with a quote", records)
	}
}

func TestExtractCSharpLongRejectedDollarPrefixRun(t *testing.T) {
	src := "class Holder {\n" + strings.Repeat("$", 65536) + "\n}\nclass Target {}\n"
	records := ExtractCSharp("test.cs", []byte(src))
	found := map[string]bool{}
	for _, r := range records {
		found[r.Name] = true
	}
	if !found["Holder"] || !found["Target"] {
		t.Fatalf("records %+v missing Holder/Target after long rejected dollar run", records)
	}
}

func TestExtractCSharpEmptyStringsAndEscapedBraces(t *testing.T) {
	src := "class Holder {\n" +
		"    string A = \"\";\n" +
		"    string B = @\"\";\n" +
		"    string C = $\"{{}}\";\n" +
		"}\n" +
		"class Target {}\n"
	records := ExtractCSharp("test.cs", []byte(src))
	found := map[string]bool{}
	for _, r := range records {
		found[r.Name] = true
	}
	if !found["Holder"] || !found["Target"] {
		t.Fatalf("records %+v missing Holder/Target after empty strings and escaped braces", records)
	}
}
