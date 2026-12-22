package symbolindex

import "testing"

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
