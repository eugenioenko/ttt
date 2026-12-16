package providers

import (
	"reflect"
	"strings"
	"testing"

	"github.com/eugenioenko/ttt/v2/internal/dap"
)

func TestAdapterSpecificFieldsReachLaunchAndAttach(t *testing.T) {
	folder := t.TempDir()
	for _, provider := range []string{"generic", "delve", "debugpy", "jsdebug"} {
		for _, request := range []string{"launch", "attach"} {
			t.Run(provider+"/"+request, func(t *testing.T) {
				args := map[string]any{"adapterOption": map[string]any{"paths": []any{"${workspaceFolder}/generated"}}}
				if request == "launch" {
					args["program"] = "main"
				} else {
					args["processId"] = 123
				}
				target := dap.Target{Request: request, Folder: folder, Arguments: args}
				adapter := For(dap.Adapter{Provider: provider})
				out, err := adapter.Arguments(target)
				want := map[string]any{"paths": []any{folder + "/generated"}}
				if err != nil || !reflect.DeepEqual(out["adapterOption"], want) {
					t.Fatalf("arguments = %v, error = %v", out, err)
				}
				args["preLaunchTask"] = "build"
				if _, err := adapter.Arguments(target); err == nil || !strings.Contains(err.Error(), "preLaunchTask") {
					t.Fatalf("preLaunchTask error = %v", err)
				}
			})
		}
	}
}
