package importerr

import (
	"context"
	"errors"
	"os"
	"syscall"
	"testing"
)

func TestCatalogAndClassification(t *testing.T) {
	seen := map[ErrorCode]bool{}
	for _, d := range Catalog() {
		if seen[d.Code] || d.Name == "" || d.Description == "" {
			t.Fatal(d)
		}
		seen[d.Code] = true
	}
	for _, tt := range []struct {
		cause error
		code  ErrorCode
	}{{os.ErrPermission, SourceOpenPermission}, {syscall.ENOSPC, CopyWriteNoSpace}, {os.ErrExist, DestinationOpenExists}, {context.Canceled, SourceOpenCancelled}, {context.DeadlineExceeded, SourceOpenTimeout}} {
		op := SourceOpen
		if tt.code == CopyWriteNoSpace {
			op = CopyWrite
		}
		if tt.code == DestinationOpenExists {
			op = DestinationOpen
		}
		err := Wrap(op, tt.cause)
		if !errors.Is(err, tt.cause) || Details(err)[0].Code != tt.code {
			t.Fatal(err, Details(err))
		}
	}
	joined := errors.Join(New(SourceChanged, "changed"), New(RollbackIdentity, "preserved"))
	if d := Details(Wrap(UnexpectedError, joined)); len(d) != 2 || d[1].Code != RollbackIdentity {
		t.Fatal(d)
	}
	var typed *Error
	if !errors.As(Wrap(SourceOpen, os.ErrNotExist), &typed) {
		t.Fatal("lost typed error")
	}
}
