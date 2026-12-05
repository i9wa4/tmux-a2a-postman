package workspace

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestTaskBodyRevisionBoundariesAndIdempotence(t *testing.T) {
	dir := t.TempDir()
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = root.Close() })
	body := bytes.Repeat([]byte("a"), maxTaskBodyBytes)
	name, digest, err := writeTaskBodyRevision(root, "op-123", body)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(name, "op-123-") || !strings.HasSuffix(name, digest+".md") {
		t.Fatalf("unexpected name %q for digest %q", name, digest)
	}
	read, err := readTaskBodyRevision(root, name, digest)
	if err != nil || !bytes.Equal(read, body) {
		t.Fatalf("read exact body: %v", err)
	}
	if repeatedName, repeatedDigest, err := writeTaskBodyRevision(root, "op-123", body); err != nil || repeatedName != name || repeatedDigest != digest {
		t.Fatalf("idempotent write: %q %q %v", repeatedName, repeatedDigest, err)
	}
	if _, _, err := writeTaskBodyRevision(root, "op-124", append(body, 'a')); err == nil {
		t.Fatal("accepted body above 1 MiB")
	}
	if _, _, err := writeTaskBodyRevision(root, "op-124", nil); err == nil {
		t.Fatal("accepted empty body")
	}
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) != 1 {
		t.Fatalf("rejected writes published files: %d, %v", len(entries), err)
	}
}

func TestTaskBodyRevisionDetectsCorruptionAndUnsafeReference(t *testing.T) {
	dir := t.TempDir()
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = root.Close() })
	name, digest, err := writeTaskBodyRevision(root, "op-456", []byte("# Body\n"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := readTaskBodyRevision(root, "../"+name, digest); err == nil {
		t.Fatal("accepted unsafe relative path")
	}
	if _, err := readTaskBodyRevision(root, name, strings.Repeat("0", 64)); err == nil {
		t.Fatal("accepted wrong digest reference")
	}
	if err := os.WriteFile(filepath.Join(dir, name), []byte("# Bad!\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := readTaskBodyRevision(root, name, digest); err == nil {
		t.Fatal("accepted modified body")
	}
	if _, _, err := writeTaskBodyRevision(root, "op-456", []byte("# Body\n")); err == nil {
		t.Fatal("overwrote or accepted conflicting file")
	}
}
