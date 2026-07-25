//go:build !fyne

package main

import (
	"os"
	"testing"
)

func TestMain(t *testing.T) {
	main()
	if os.Stdout == nil {
		t.Fatal("stdout is nil")
	}
}
