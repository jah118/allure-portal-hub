package model

import "testing"

func TestBranchIdentityMatchesStorage(t *testing.T) {
	for _, branch := range []string{" main", "main ", "\tmain", "main\n", ""} {
		if ValidBranch(branch) {
			t.Fatalf("accepted a branch that upstream would trim: %q", branch)
		}
	}
	if !ValidBranch("feature/nested-name") {
		t.Fatal("full branch names must be preserved")
	}
}
