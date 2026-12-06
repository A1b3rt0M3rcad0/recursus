package filesystem

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/A1b3rt0M3rcad0/recursus/internal/domain/sources"
)

func TestArtifactStoreWritesPrivateContentWithContentAddressAndChecksum(t *testing.T) {
	store, err := NewArtifactStore(filepath.Join(t.TempDir(), "raw"), 1024)
	if err != nil {
		t.Fatal(err)
	}
	content := "municipality_ibge,name\n4207304,Imbituba\n"
	validated := false
	blob, err := store.PutValidated(context.Background(), strings.NewReader(content), func(reader io.Reader) error {
		staged, readErr := io.ReadAll(reader)
		if readErr != nil {
			return readErr
		}
		if string(staged) != content {
			return errors.New("validator did not read exact staged content")
		}
		validated = true
		return nil
	})
	if err != nil {
		t.Fatalf("PutValidated() error = %v", err)
	}
	if !validated {
		t.Fatal("PutValidated() did not validate staged content before promotion")
	}
	expected := sha256.Sum256([]byte(content))
	if blob.SHA256 != hex.EncodeToString(expected[:]) || blob.StorageKey != sources.StorageKey(blob.SHA256) || blob.SizeBytes != int64(len(content)) {
		t.Fatalf("Put() = %#v, content address or size mismatch", blob)
	}
	file, err := store.Open(context.Background(), blob.StorageKey)
	if err != nil {
		t.Fatalf("Open() error = %v", err)
	}
	defer file.Close()
	stored, err := io.ReadAll(file)
	if err != nil || string(stored) != content {
		t.Fatalf("stored content = %q, error = %v", stored, err)
	}
	path := filepath.Join(store.root, filepath.FromSlash(blob.StorageKey))
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0600 {
		t.Fatalf("artifact permissions = %o, want 600", info.Mode().Perm())
	}
	rootInfo, err := os.Stat(store.root)
	if err != nil {
		t.Fatal(err)
	}
	if rootInfo.Mode().Perm() != 0700 {
		t.Fatalf("storage root permissions = %o, want 700", rootInfo.Mode().Perm())
	}
}

func TestArtifactStoreValidatorCanRewindStagedContent(t *testing.T) {
	store, err := NewArtifactStore(filepath.Join(t.TempDir(), "raw"), 1024)
	if err != nil {
		t.Fatal(err)
	}
	content := "exercise;instrument_code\n2023;00123\n"
	_, err = store.PutValidated(context.Background(), strings.NewReader(content), func(reader io.Reader) error {
		seeker, ok := reader.(io.Seeker)
		if !ok {
			return errors.New("staged reader cannot be rewound")
		}
		first, err := io.ReadAll(reader)
		if err != nil {
			return err
		}
		if _, err := seeker.Seek(0, io.SeekStart); err != nil {
			return err
		}
		second, err := io.ReadAll(reader)
		if err != nil {
			return err
		}
		if string(first) != content || string(second) != content {
			return errors.New("rewound reader did not return original content")
		}
		return nil
	})
	if err != nil {
		t.Fatalf("PutValidated() rewind error = %v", err)
	}
}

func TestArtifactStoreIsIdempotentForSameContentAndRejectsUnsafeKeys(t *testing.T) {
	store, err := NewArtifactStore(filepath.Join(t.TempDir(), "raw"), 1024)
	if err != nil {
		t.Fatal(err)
	}
	first, err := store.Put(context.Background(), strings.NewReader("same content"))
	if err != nil {
		t.Fatal(err)
	}
	second, err := store.Put(context.Background(), strings.NewReader("same content"))
	if err != nil {
		t.Fatal(err)
	}
	if first != second {
		t.Fatalf("same content produced different blob keys: %#v / %#v", first, second)
	}
	for _, key := range []string{"../../secret", "sha256/../../secret", "sha256/aa/bb/" + strings.Repeat("z", 64)} {
		if _, err := store.Open(context.Background(), key); !errors.Is(err, sources.ErrNotFound) {
			t.Fatalf("Open(%q) error = %v, want not found", key, err)
		}
	}
}

func TestArtifactStoreEnforcesSizeAndEmptyLimits(t *testing.T) {
	store, err := NewArtifactStore(filepath.Join(t.TempDir(), "raw"), 4)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.Put(context.Background(), strings.NewReader("12345")); !errors.Is(err, sources.ErrTooLarge) {
		t.Fatalf("oversize Put() error = %v, want size limit", err)
	}
	if _, err := store.Put(context.Background(), strings.NewReader("")); !errors.Is(err, sources.ErrEmptyArtifact) {
		t.Fatalf("empty Put() error = %v, want empty artifact", err)
	}
	entries, err := os.ReadDir(filepath.Join(store.root, ".tmp"))
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Fatalf("temporary files remained after rejected writes: %v", entries)
	}
}

func TestArtifactStoreValidatedPutDoesNotPersistRejectedContent(t *testing.T) {
	store, err := NewArtifactStore(filepath.Join(t.TempDir(), "raw"), 1024)
	if err != nil {
		t.Fatal(err)
	}
	validationErr := errors.New("classification rejected")
	_, err = store.PutValidated(context.Background(), strings.NewReader("synthetic payload"), func(reader io.Reader) error {
		payload, readErr := io.ReadAll(reader)
		if readErr != nil {
			return readErr
		}
		if string(payload) != "synthetic payload" {
			t.Fatalf("validator read %q, want exact payload", payload)
		}
		return validationErr
	})
	if !errors.Is(err, validationErr) {
		t.Fatalf("PutValidated() error = %v, want validation error", err)
	}
	entries, err := os.ReadDir(store.root)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].Name() != ".tmp" {
		t.Fatalf("rejected content was persisted: %v", entries)
	}
	temporary, err := os.ReadDir(filepath.Join(store.root, ".tmp"))
	if err != nil {
		t.Fatal(err)
	}
	if len(temporary) != 0 {
		t.Fatalf("temporary content remained after rejected validation: %v", temporary)
	}
}

func TestArtifactStoreDetectsContentCorruptionOnRead(t *testing.T) {
	store, err := NewArtifactStore(filepath.Join(t.TempDir(), "raw"), 1024)
	if err != nil {
		t.Fatal(err)
	}
	blob, err := store.Put(context.Background(), strings.NewReader("original"))
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(store.root, filepath.FromSlash(blob.StorageKey))
	if err := os.WriteFile(path, []byte("tampered"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Open(context.Background(), blob.StorageKey); !errors.Is(err, sources.ErrCorruptArtifact) {
		t.Fatalf("Open() error = %v, want corrupt artifact", err)
	}
}

func TestArtifactStoreHonorsCanceledContext(t *testing.T) {
	store, err := NewArtifactStore(filepath.Join(t.TempDir(), "raw"), 1024)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := store.Put(ctx, strings.NewReader("payload")); !errors.Is(err, context.Canceled) {
		t.Fatalf("Put() error = %v, want context cancellation", err)
	}
}
