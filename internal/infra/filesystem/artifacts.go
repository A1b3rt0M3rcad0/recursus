package filesystem

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/A1b3rt0M3rcad0/recursus/internal/domain/sources"
)

var storageKeyPattern = regexp.MustCompile(`^sha256/[a-f0-9]{2}/[a-f0-9]{2}/[a-f0-9]{64}$`)

type ArtifactStore struct {
	root     string
	maxBytes int64
}

func NewArtifactStore(root string, maxBytes int64) (ArtifactStore, error) {
	if strings.TrimSpace(root) == "" || maxBytes < 1 {
		return ArtifactStore{}, errors.New("invalid raw artifact storage configuration")
	}
	absRoot, err := filepath.Abs(root)
	if err != nil {
		return ArtifactStore{}, err
	}
	if err := os.MkdirAll(filepath.Join(absRoot, ".tmp"), 0700); err != nil {
		return ArtifactStore{}, err
	}
	if err := os.Chmod(absRoot, 0700); err != nil {
		return ArtifactStore{}, err
	}
	if err := os.Chmod(filepath.Join(absRoot, ".tmp"), 0700); err != nil {
		return ArtifactStore{}, err
	}
	return ArtifactStore{root: absRoot, maxBytes: maxBytes}, nil
}

func (store ArtifactStore) MaxBytes() int64 {
	return store.maxBytes
}

func (store ArtifactStore) Put(ctx context.Context, source io.Reader) (sources.StoredBlob, error) {
	return store.PutValidated(ctx, source, nil)
}

func (store ArtifactStore) PutValidated(ctx context.Context, source io.Reader, validate func(io.Reader) error) (sources.StoredBlob, error) {
	if source == nil || store.root == "" || store.maxBytes < 1 {
		return sources.StoredBlob{}, sources.ErrInvalid
	}
	temporary, err := os.CreateTemp(filepath.Join(store.root, ".tmp"), "artifact-*")
	if err != nil {
		return sources.StoredBlob{}, err
	}
	temporaryPath := temporary.Name()
	defer os.Remove(temporaryPath)
	if err := temporary.Chmod(0600); err != nil {
		_ = temporary.Close()
		return sources.StoredBlob{}, err
	}
	hasher := sha256.New()
	limited := io.LimitReader(contextReader{ctx: ctx, reader: source}, store.maxBytes+1)
	size, err := io.Copy(io.MultiWriter(temporary, hasher), limited)
	if err != nil {
		_ = temporary.Close()
		return sources.StoredBlob{}, err
	}
	if size > store.maxBytes {
		_ = temporary.Close()
		return sources.StoredBlob{}, sources.ErrTooLarge
	}
	if size == 0 {
		_ = temporary.Close()
		return sources.StoredBlob{}, sources.ErrEmptyArtifact
	}
	if validate != nil {
		if _, err := temporary.Seek(0, io.SeekStart); err != nil {
			_ = temporary.Close()
			return sources.StoredBlob{}, err
		}
		if err := validate(contextReader{ctx: ctx, reader: temporary}); err != nil {
			_ = temporary.Close()
			return sources.StoredBlob{}, err
		}
	}
	if err := ctx.Err(); err != nil {
		_ = temporary.Close()
		return sources.StoredBlob{}, err
	}
	if err := temporary.Sync(); err != nil {
		_ = temporary.Close()
		return sources.StoredBlob{}, err
	}
	if err := temporary.Close(); err != nil {
		return sources.StoredBlob{}, err
	}
	digest := hex.EncodeToString(hasher.Sum(nil))
	key := sources.StorageKey(digest)
	destination, err := store.path(key)
	if err != nil {
		return sources.StoredBlob{}, err
	}
	if err := os.MkdirAll(filepath.Dir(destination), 0700); err != nil {
		return sources.StoredBlob{}, err
	}
	if err := os.Chmod(filepath.Dir(destination), 0700); err != nil {
		return sources.StoredBlob{}, err
	}
	if err := os.Rename(temporaryPath, destination); err != nil {
		return sources.StoredBlob{}, err
	}
	if err := os.Chmod(destination, 0600); err != nil {
		return sources.StoredBlob{}, err
	}
	if err := syncDirectory(filepath.Dir(destination)); err != nil {
		return sources.StoredBlob{}, err
	}
	return sources.StoredBlob{SHA256: digest, StorageKey: key, SizeBytes: size}, nil
}

func (store ArtifactStore) Open(ctx context.Context, storageKey string) (io.ReadCloser, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	path, err := store.path(storageKey)
	if err != nil {
		return nil, sources.ErrNotFound
	}
	file, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, sources.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	info, err := file.Stat()
	if err != nil {
		_ = file.Close()
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Size() < 1 || info.Size() > store.maxBytes {
		_ = file.Close()
		return nil, sources.ErrCorruptArtifact
	}
	hasher := sha256.New()
	if _, err := io.Copy(hasher, contextReader{ctx: ctx, reader: file}); err != nil {
		_ = file.Close()
		return nil, err
	}
	parts := strings.Split(storageKey, "/")
	if hex.EncodeToString(hasher.Sum(nil)) != parts[len(parts)-1] {
		_ = file.Close()
		return nil, sources.ErrCorruptArtifact
	}
	if _, err := file.Seek(0, io.SeekStart); err != nil {
		_ = file.Close()
		return nil, err
	}
	return file, nil
}

func (store ArtifactStore) Delete(_ context.Context, storageKey string) error {
	path, err := store.path(storageKey)
	if err != nil {
		return sources.ErrNotFound
	}
	err = os.Remove(path)
	if errors.Is(err, os.ErrNotExist) {
		return sources.ErrNotFound
	}
	return err
}

func (store ArtifactStore) path(storageKey string) (string, error) {
	if store.root == "" || !storageKeyPattern.MatchString(storageKey) {
		return "", sources.ErrInvalid
	}
	parts := strings.Split(storageKey, "/")
	if storageKey != sources.StorageKey(parts[len(parts)-1]) {
		return "", sources.ErrInvalid
	}
	root, err := filepath.Abs(store.root)
	if err != nil {
		return "", err
	}
	path := filepath.Join(root, filepath.FromSlash(storageKey))
	relative, err := filepath.Rel(root, path)
	if err != nil || relative == "." || relative == ".." || strings.HasPrefix(relative, ".."+string(filepath.Separator)) {
		return "", sources.ErrInvalid
	}
	return path, nil
}

func syncDirectory(path string) error {
	directory, err := os.Open(path)
	if err != nil {
		return fmt.Errorf("open raw artifact directory: %w", err)
	}
	defer directory.Close()
	return directory.Sync()
}

type contextReader struct {
	ctx    context.Context
	reader io.Reader
}

func (reader contextReader) Read(buffer []byte) (int, error) {
	if err := reader.ctx.Err(); err != nil {
		return 0, err
	}
	return reader.reader.Read(buffer)
}

func (reader contextReader) Seek(offset int64, whence int) (int64, error) {
	if err := reader.ctx.Err(); err != nil {
		return 0, err
	}
	seeker, ok := reader.reader.(io.Seeker)
	if !ok {
		return 0, errors.New("underlying reader does not support seeking")
	}
	return seeker.Seek(offset, whence)
}

func (reader contextReader) ReadAt(buffer []byte, offset int64) (int, error) {
	if err := reader.ctx.Err(); err != nil {
		return 0, err
	}
	readerAt, ok := reader.reader.(io.ReaderAt)
	if !ok {
		return 0, errors.New("underlying reader does not support random access")
	}
	return readerAt.ReadAt(buffer, offset)
}
