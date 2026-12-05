package workspace

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"syscall"
	"unicode/utf8"
)

const maxTaskBodyBytes = 1 << 20

// writeTaskBodyRevision publishes one immutable authored Markdown revision in
// an already-open task directory under LogbookRoot. The caller owns the task
// intent and metadata commit; the returned name is not authoritative until the
// shared metadata references it.
func writeTaskBodyRevision(root *os.Root, operationID string, body []byte) (string, string, error) {
	if !validTaskOperationID(operationID) {
		return "", "", errors.New("invalid task operation ID")
	}
	if !validTaskBody(body) {
		return "", "", errors.New("task body must be 1..1048576 bytes of UTF-8 Markdown without NUL")
	}
	digestBytes := sha256.Sum256(body)
	digest := hex.EncodeToString(digestBytes[:])
	name := operationID + "-" + digest + ".md"

	f, err := root.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL|syscall.O_NOFOLLOW, 0o600)
	if errors.Is(err, os.ErrExist) {
		prior, readErr := readTaskBodyRevision(root, name, digest)
		if readErr != nil {
			return "", "", readErr
		}
		if !bytes.Equal(prior, body) {
			return "", "", errors.New("task body revision conflicts with existing bytes")
		}
		existing, openErr := root.OpenFile(name, os.O_RDONLY|syscall.O_NOFOLLOW, 0)
		if openErr != nil {
			return "", "", openErr
		}
		syncErr := existing.Sync()
		closeErr := existing.Close()
		if syncErr != nil {
			return "", "", syncErr
		}
		if closeErr != nil {
			return "", "", closeErr
		}
		return name, digest, syncDirectory(root)
	}
	if err != nil {
		return "", "", err
	}
	_, writeErr := f.Write(body)
	if writeErr == nil {
		writeErr = f.Sync()
	}
	closeErr := f.Close()
	if writeErr != nil {
		return "", "", writeErr
	}
	if closeErr != nil {
		return "", "", closeErr
	}
	if err := syncDirectory(root); err != nil {
		return "", "", err
	}
	return name, digest, nil
}

// readTaskBodyRevision verifies the exact immutable bytes named by committed
// metadata. Reads never create or repair files.
func readTaskBodyRevision(root *os.Root, name, digest string) ([]byte, error) {
	if !validTaskBodyName(name, digest) {
		return nil, errors.New("invalid task body revision reference")
	}
	f, err := root.OpenFile(name, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	before, err := f.Stat()
	if err != nil || !privateInfo(before, false) || before.Size() < 1 || before.Size() > maxTaskBodyBytes {
		return nil, errors.New("task body revision is not a private regular file within size limit")
	}
	body, err := io.ReadAll(io.LimitReader(f, maxTaskBodyBytes+1))
	if err != nil {
		return nil, err
	}
	after, err := f.Stat()
	if err != nil {
		return nil, err
	}
	pathInfo, err := root.Lstat(name)
	if err != nil || !os.SameFile(before, pathInfo) || before.Size() != after.Size() || !before.ModTime().Equal(after.ModTime()) || !validTaskBody(body) {
		return nil, errors.New("task body revision changed or is invalid")
	}
	actual := sha256.Sum256(body)
	if hex.EncodeToString(actual[:]) != digest {
		return nil, fmt.Errorf("task body revision digest mismatch: %s", name)
	}
	return body, nil
}

func validTaskBody(body []byte) bool {
	return len(body) >= 1 && len(body) <= maxTaskBodyBytes && utf8.Valid(body) && bytes.IndexByte(body, 0) < 0
}

func validTaskBodyName(name, digest string) bool {
	if len(digest) != 64 || strings.ToLower(digest) != digest {
		return false
	}
	if _, err := hex.DecodeString(digest); err != nil {
		return false
	}
	suffix := "-" + digest + ".md"
	return strings.HasSuffix(name, suffix) && validTaskOperationID(strings.TrimSuffix(name, suffix))
}

func validTaskOperationID(id string) bool {
	if len(id) < 1 || len(id) > 128 {
		return false
	}
	for _, c := range id {
		if c != '-' && (c < '0' || c > '9') && (c < 'A' || c > 'Z') && (c < 'a' || c > 'z') {
			return false
		}
	}
	return true
}
