package apperr

import (
	"errors"
	"testing"
)

func TestErrorWrappingAndRefsAreIsolated(t *testing.T) {
	cause := errors.New("database detail")
	err := Wrap(StorageError, "read subscription", cause)
	if !errors.Is(err, cause) || CodeOf(err) != StorageError {
		t.Fatalf("unexpected wrapped error: %v", err)
	}
	withRefs := WithRefs(New(InUse, "in use"), []string{"egress-a"})
	if !Is(withRefs, InUse) || len(withRefs.Refs) != 1 || withRefs.Refs[0] != "egress-a" {
		t.Fatalf("unexpected refs: %+v", withRefs)
	}
	refs := []string{"one"}
	withRefs = WithRefs(New(InUse, "in use"), refs)
	refs[0] = "mutated"
	if withRefs.Refs[0] != "one" {
		t.Fatal("refs alias caller memory")
	}
}

func TestNonDomainErrorsAreStorageErrors(t *testing.T) {
	if got := CodeOf(errors.New("secret database error")); got != StorageError {
		t.Fatalf("CodeOf=%q", got)
	}
}
