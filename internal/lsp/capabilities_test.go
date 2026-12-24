package lsp

import (
	"encoding/json"
	"testing"
)

func TestInitializeAdvertisesHoverSignatureHelpAndReferences(t *testing.T) {
	_, _, params := initializeWith(t, `{}`)
	var p struct {
		Capabilities struct {
			TextDocument map[string]json.RawMessage `json:"textDocument"`
		} `json:"capabilities"`
	}
	if err := json.Unmarshal(params, &p); err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]string{
		"hover":         `{"contentFormat":["markdown","plaintext"]}`,
		"signatureHelp": `{"signatureInformation":{"parameterInformation":{"labelOffsetSupport":true}}}`,
		"references":    `{}`,
	} {
		if got := string(p.Capabilities.TextDocument[name]); got != want {
			t.Errorf("%s = %s, want %s", name, got, want)
		}
	}
}
