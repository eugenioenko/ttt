package app

import "testing"

func TestRepoTaskRunnerLifecycle(t *testing.T) {
	var runner repoTaskRunner
	if runner.running() != "" {
		t.Fatalf("running() = %q, want empty", runner.running())
	}

	ctx := runner.start("Checking out")
	if runner.running() != "Checking out" {
		t.Fatalf("running() = %q, want Checking out", runner.running())
	}
	if ctx.Err() != nil {
		t.Fatal("task context cancelled at start")
	}

	runner.stop()
	if ctx.Err() == nil {
		t.Fatal("task context not cancelled by stop")
	}
	if runner.running() != "" {
		t.Fatalf("running() = %q after stop, want empty", runner.running())
	}

	ctx = runner.start("Pushing")
	runner.stop()
	if ctx.Err() == nil {
		t.Fatal("restarted task context not cancelled by stop")
	}
}

func TestRepositoryResourcesForRepoTask(t *testing.T) {
	tests := []struct {
		name string
		ops  []RepoOp
		want RepositoryResource
	}{
		{name: "push", ops: []RepoOp{OpPush}, want: RepositoryWorktree},
		{name: "branch", ops: []RepoOp{{Name: "branch"}}, want: RepositoryWorktree | RepositoryHistory},
		{name: "checkout", ops: []RepoOp{{Name: "checkout"}}, want: RepositoryWorktree | RepositoryHistory},
		{name: "commit", ops: []RepoOp{OpCommit("message")}, want: RepositoryWorktree | RepositoryHistory},
		{name: "pull", ops: []RepoOp{OpPull}, want: RepositoryWorktree | RepositoryHistory},
		{name: "sync", ops: []RepoOp{OpPull, OpPush}, want: RepositoryWorktree | RepositoryHistory},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := repositoryResourcesForTask(RepoTask{Ops: test.ops}); got != test.want {
				t.Fatalf("resources = %b, want %b", got, test.want)
			}
		})
	}
}
