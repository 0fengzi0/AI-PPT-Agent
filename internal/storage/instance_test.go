package storage

import (
	"strings"
	"testing"
)

func TestApplicationRootIsSingleInstance(t *testing.T) {
	root := t.TempDir()
	first, e := New(root)
	if e != nil {
		t.Fatal(e)
	}
	second, e := New(root)
	if e == nil {
		second.Close()
		t.Fatal("expected single instance lock")
	}
	if !strings.Contains(e.Error(), "APP_ALREADY_RUNNING") {
		t.Fatalf("unexpected lock error: %v", e)
	}
	first.Close()
	third, e := New(root)
	if e != nil {
		t.Fatal(e)
	}
	third.Close()
}
