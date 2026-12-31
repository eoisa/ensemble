//go:build linux || darwin

package main

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

func TestBoundedFileInputs(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "source")
	link := filepath.Join(dir, "alias")
	if err := os.WriteFile(path, []byte("1234"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(path, link); err != nil {
		t.Fatal(err)
	}
	if got, err := boundedFile(link, 4); err != nil || string(got) != "1234" {
		t.Fatal("regular input through operator link", err)
	}
	for _, name := range []string{dir, path, link, os.DevNull} {
		if _, err := boundedFile(name, 3); err == nil {
			t.Fatal("read an oversized or non-regular input")
		}
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := syscall.Mkfifo(path, 0600); err != nil {
		t.Fatal(err)
	}
	rejected := make(chan error, 1)
	go func() {
		_, err := boundedFile(link, 64)
		rejected <- err
	}()
	select {
	case err := <-rejected:
		if err == nil {
			t.Fatal("read a pipe")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("waited for an input writer")
	}
}
