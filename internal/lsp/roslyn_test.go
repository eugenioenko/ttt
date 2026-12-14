package lsp

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

// resolvedTempDir returns a temp directory with symlinks resolved, matching the
// root normalization discovery applies before walking.
func resolvedTempDir(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	resolved, err := filepath.EvalSymlinks(dir)
	if err != nil {
		t.Fatal(err)
	}
	return resolved
}

// roslynBoundary returns a directory holding two solutions, which discovery
// reads as ambiguous and stops at, so a search never ascends into directories
// outside the fixture.
func roslynBoundary(t *testing.T) string {
	t.Helper()
	boundary := resolvedTempDir(t)
	writeMarkerFile(t, filepath.Join(boundary, "One.sln"))
	writeMarkerFile(t, filepath.Join(boundary, "Two.sln"))
	return boundary
}

func roslynFixtureRoot(t *testing.T) string {
	t.Helper()
	root := filepath.Join(roslynBoundary(t), "project")
	if err := os.MkdirAll(root, 0o755); err != nil {
		t.Fatal(err)
	}
	return root
}

func TestFindRoslynWorkspacePrefersRootSolution(t *testing.T) {
	root := resolvedTempDir(t)
	writeMarkerFile(t, filepath.Join(root, "App.sln"))
	writeMarkerFile(t, filepath.Join(root, "src", "App.csproj"))

	solution, projects, err := FindRoslynWorkspace(context.Background(), root)
	if err != nil {
		t.Fatal(err)
	}
	if solution != filepath.Join(root, "App.sln") {
		t.Errorf("solution = %q", solution)
	}
	if len(projects) != 0 {
		t.Errorf("projects = %v, want none", projects)
	}
}

func TestFindRoslynWorkspaceFindsSolutionInAncestor(t *testing.T) {
	root := resolvedTempDir(t)
	writeMarkerFile(t, filepath.Join(root, "App.sln"))
	start := filepath.Join(root, "src", "App")

	solution, _, err := FindRoslynWorkspace(context.Background(), start)
	if err != nil {
		t.Fatal(err)
	}
	if solution != filepath.Join(root, "App.sln") {
		t.Errorf("solution = %q", solution)
	}
}

func TestFindRoslynWorkspaceFindsSingleNestedSolution(t *testing.T) {
	root := roslynFixtureRoot(t)
	nested := filepath.Join(root, "src", "App.sln")
	writeMarkerFile(t, nested)

	solution, _, err := FindRoslynWorkspace(context.Background(), root)
	if err != nil {
		t.Fatal(err)
	}
	if solution != nested {
		t.Errorf("solution = %q, want %q", solution, nested)
	}
}

func TestFindRoslynWorkspaceFallsBackToProjects(t *testing.T) {
	root := roslynFixtureRoot(t)
	writeMarkerFile(t, filepath.Join(root, "src", "A", "A.csproj"))
	writeMarkerFile(t, filepath.Join(root, "src", "B", "B.csproj"))
	writeMarkerFile(t, filepath.Join(root, "src", "A", "bin", "Ignored.csproj"))
	writeMarkerFile(t, filepath.Join(root, "src", "A", "obj", "Ignored.csproj"))

	_, projects, err := FindRoslynWorkspace(context.Background(), root)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{
		filepath.Join(root, "src", "A", "A.csproj"),
		filepath.Join(root, "src", "B", "B.csproj"),
	}
	if len(projects) != len(want) {
		t.Fatalf("projects = %v, want %v", projects, want)
	}
	for i := range want {
		if projects[i] != want[i] {
			t.Errorf("projects[%d] = %q, want %q", i, projects[i], want[i])
		}
	}
}

func TestOpenRoslynWorkspaceSendsSolutionOpen(t *testing.T) {
	root := resolvedTempDir(t)
	solution := filepath.Join(root, "App.sln")
	writeMarkerFile(t, solution)
	c, server := pipeClient(t)
	done := make(chan struct{})
	go func() {
		_ = c.OpenRoslynWorkspace(context.Background(), root)
		close(done)
	}()

	message := receiveWithin(t, server)
	<-done
	if message.Method != "solution/open" {
		t.Fatalf("method = %q, want solution/open", message.Method)
	}
	var params roslynSolutionParams
	if err := json.Unmarshal(message.Params, &params); err != nil {
		t.Fatal(err)
	}
	if params.Solution != FileURI(solution) {
		t.Errorf("solution = %q, want %q", params.Solution, FileURI(solution))
	}
}

func TestOpenRoslynWorkspaceSendsProjectOpen(t *testing.T) {
	root := roslynFixtureRoot(t)
	project := filepath.Join(root, "App.csproj")
	writeMarkerFile(t, project)
	c, server := pipeClient(t)
	done := make(chan struct{})
	go func() {
		_ = c.OpenRoslynWorkspace(context.Background(), root)
		close(done)
	}()

	message := receiveWithin(t, server)
	<-done
	if message.Method != "project/open" {
		t.Fatalf("method = %q, want project/open", message.Method)
	}
	var params roslynProjectsParams
	if err := json.Unmarshal(message.Params, &params); err != nil {
		t.Fatal(err)
	}
	if len(params.Projects) != 1 || params.Projects[0] != FileURI(project) {
		t.Errorf("projects = %v, want [%q]", params.Projects, FileURI(project))
	}
}

// signalingWriteCloser reports when the first frame starts writing, so a test
// can cancel only once the notification is blocked on an unread pipe.
type signalingWriteCloser struct {
	*io.PipeWriter
	started chan struct{}
	once    sync.Once
}

func (w *signalingWriteCloser) Write(p []byte) (int, error) {
	w.once.Do(func() { close(w.started) })
	return w.PipeWriter.Write(p)
}

func TestOpenRoslynWorkspaceStopsWhenCanceled(t *testing.T) {
	root := t.TempDir()
	writeMarkerFile(t, filepath.Join(root, "App.sln"))
	_, clientW := io.Pipe()
	writer := &signalingWriteCloser{PipeWriter: clientW, started: make(chan struct{})}
	c := newClient(blockingReader(t), writer, ClientHooks{})
	t.Cleanup(c.Close)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- c.OpenRoslynWorkspace(ctx, root) }()
	select {
	case <-writer.started:
	case <-time.After(5 * time.Second):
		t.Fatal("client never wrote solution/open")
	}
	cancel()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("err = %v, want context.Canceled", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("OpenRoslynWorkspace waited for an unread stdin write")
	}
}

func TestIsRoslynServer(t *testing.T) {
	cases := []struct {
		key     string
		command []string
		want    bool
	}{
		{"roslyn", []string{"roslyn-language-server", "--stdio"}, true},
		{"csharp", []string{"dotnet", "/opt/roslyn/Microsoft.CodeAnalysis.LanguageServer.dll"}, true},
		{"csharp", []string{"csharp-ls"}, false},
		{"gopls", []string{"gopls"}, false},
	}
	for _, tc := range cases {
		if got := isRoslynServer(tc.key, tc.command); got != tc.want {
			t.Errorf("isRoslynServer(%q, %v) = %v, want %v", tc.key, tc.command, got, tc.want)
		}
	}
}

func TestFindRoslynWorkspaceEmptyRoot(t *testing.T) {
	if solution, projects, err := FindRoslynWorkspace(context.Background(), ""); solution != "" || len(projects) != 0 || err != nil {
		t.Errorf("got %q, %v, %v", solution, projects, err)
	}
}

func TestFindRoslynWorkspaceFollowsSymlinkedRoot(t *testing.T) {
	real := resolvedTempDir(t)
	writeMarkerFile(t, filepath.Join(real, "App.sln"))
	writeMarkerFile(t, filepath.Join(real, "src", "App.csproj"))
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(filepath.Join(real, "src"), link); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}

	solution, _, err := FindRoslynWorkspace(context.Background(), link)
	if err != nil {
		t.Fatal(err)
	}
	if solution != filepath.Join(real, "App.sln") {
		t.Errorf("solution = %q, want %q", solution, filepath.Join(real, "App.sln"))
	}
}

func TestFindRoslynWorkspaceMissingRoot(t *testing.T) {
	root := filepath.Join(roslynBoundary(t), "nonexistent-ttt-root")
	if solution, projects, err := FindRoslynWorkspace(context.Background(), root); solution != "" || len(projects) != 0 || err != nil {
		t.Errorf("got %q, %v, %v", solution, projects, err)
	}
}

func TestSolutionAtOrAboveStopsWhenCanceled(t *testing.T) {
	root := roslynFixtureRoot(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	solution, err := solutionAtOrAbove(ctx, root)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want context.Canceled", err)
	}
	if solution != "" {
		t.Errorf("solution = %q, want none", solution)
	}
}

func TestFindProjectFilesStopsWalkingWhenCanceled(t *testing.T) {
	root := t.TempDir()
	writeMarkerFile(t, filepath.Join(root, "a.csproj"))
	writeMarkerFile(t, filepath.Join(root, "b.csproj"))
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	match := func(name string) bool {
		if name == "a.csproj" {
			cancel()
		}
		return isProjectFile(name)
	}

	projects, err := findProjectFiles(ctx, root, match, maxRoslynProjects)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want context.Canceled", err)
	}
	if projects != nil {
		t.Errorf("projects = %v, want none", projects)
	}
}

func TestParseRoslynCompletionComplexEdit(t *testing.T) {
	command := Command{
		Command: RoslynCommandCompletionComplexEdit,
		Arguments: []json.RawMessage{
			json.RawMessage(`{"uri":"file:///a.cs"}`),
			json.RawMessage(`{"range":{"start":{"line":1,"character":2},"end":{"line":1,"character":5}},"newText":"Speak()"}`),
			json.RawMessage(`true`),
			json.RawMessage(`9`),
		},
	}
	edit, snippet, offset, ok := ParseRoslynCompletionComplexEdit(command)
	if !ok || !snippet || offset != 9 {
		t.Fatalf("parse = (%+v, %v, %d, %v), want the command's edit, snippet and offset", edit, snippet, offset, ok)
	}
	if edit.Range.Start != (Position{Line: 1, Character: 2}) || edit.NewText != "Speak()" {
		t.Fatalf("edit = %+v, want the server's text edit", edit)
	}
	if _, _, _, ok := ParseRoslynCompletionComplexEdit(Command{Command: "other"}); ok {
		t.Fatal("unrelated command parsed as a completion complex edit")
	}
}

func TestFindRoslynWorkspaceStopsWhenCanceled(t *testing.T) {
	root := t.TempDir()
	writeMarkerFile(t, filepath.Join(root, "src", "App.csproj"))
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	solution, projects, err := FindRoslynWorkspace(ctx, root)
	if err == nil {
		t.Fatalf("got solution %q projects %v, want the cancellation error", solution, projects)
	}
	if !errors.Is(err, context.Canceled) {
		t.Errorf("err = %v, want context.Canceled", err)
	}
}
