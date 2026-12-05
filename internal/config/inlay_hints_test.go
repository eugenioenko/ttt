package config

import (
	"encoding/json"
	"testing"
)

func TestInlayHintsPrecedenceAndRoundTrip(t *testing.T) {
	for _, tc := range []struct {
		name, input     string
		ts, js, goHints bool
	}{
		{name: "omitted", input: `{}`},
		{name: "global on", input: `{"inlayHints":true}`, ts: true, js: true, goHints: true},
		{name: "server opt in", input: `{"servers":{"typescript":{"inlayHints":true}}}`, ts: true, js: true},
		{name: "language opt in", input: `{"servers":{"typescript":{"inlayHintsByLanguage":{"typescript":true}}}}`, ts: true},
		{name: "language overrides server", input: `{"servers":{"typescript":{"inlayHints":true,"inlayHintsByLanguage":{"javascript":false}}}}`, ts: true},
		{name: "global off overrides opt in", input: `{"inlayHints":false,"servers":{"typescript":{"inlayHints":true,"inlayHintsByLanguage":{"typescript":true}}}}`},
		{name: "global on overrides opt out", input: `{"inlayHints":true,"servers":{"typescript":{"inlayHints":false,"inlayHintsByLanguage":{"typescript":false}}}}`, ts: true, js: true, goHints: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var settings LSPSettings
			if err := json.Unmarshal([]byte(tc.input), &settings); err != nil {
				t.Fatal(err)
			}
			for round := 0; round < 2; round++ {
				for _, lang := range []struct {
					server, id string
					want       bool
				}{
					{"typescript", "typescript", tc.ts}, {"typescript", "javascript", tc.js}, {"go", "go", tc.goHints},
				} {
					if got := settings.IsInlayHintsEnabled(lang.server, lang.id); got != lang.want {
						t.Errorf("%s/%s = %v, want %v", lang.server, lang.id, got, lang.want)
					}
				}
				data, err := json.Marshal(settings)
				if err != nil {
					t.Fatal(err)
				}
				settings = LSPSettings{}
				if err := json.Unmarshal(data, &settings); err != nil {
					t.Fatal(err)
				}
			}
		})
	}
}
