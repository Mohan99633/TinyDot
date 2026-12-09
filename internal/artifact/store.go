package artifact

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"

	"github.com/Mohan99633/TinyDot/internal/hardware"
	"github.com/Mohan99633/TinyDot/internal/manifest"
	"github.com/gofrs/flock"
	_ "github.com/mattn/go-sqlite3"
)

type Store struct {
	root string
	db   *sql.DB
}

var errArtifactContent = errors.New("invalid artifact content")

func Open(root string) (*Store, error) {
	if err := os.MkdirAll(filepath.Join(root, "blobs", "sha256"), 0700); err != nil {
		return nil, err
	}
	// Create the database privately before SQLite opens it.
	file, err := os.OpenFile(filepath.Join(root, "models.db"), os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return nil, err
	}
	if err := file.Close(); err != nil {
		return nil, err
	}
	db, err := sql.Open("sqlite3", file.Name())
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	_, err = db.Exec(`PRAGMA busy_timeout=5000;
	CREATE TABLE IF NOT EXISTS models (id TEXT PRIMARY KEY, manifest TEXT NOT NULL);
	CREATE TABLE IF NOT EXISTS pipelines (id TEXT PRIMARY KEY, definition TEXT NOT NULL)`)
	if err != nil {
		db.Close()
		return nil, fmt.Errorf("initialize model database: %w", err)
	}
	return &Store{root: root, db: db}, nil
}

func (s *Store) Close() error { return s.db.Close() }

func (s *Store) List(ctx context.Context) ([]manifest.Manifest, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT manifest FROM models ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	models := []manifest.Manifest{}
	for rows.Next() {
		var raw string
		var m manifest.Manifest
		if err := rows.Scan(&raw); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(raw), &m); err != nil {
			return nil, err
		}
		models = append(models, m)
	}
	return models, rows.Err()
}

func (s *Store) Model(ctx context.Context, id string) (manifest.Manifest, error) {
	var raw string
	var m manifest.Manifest
	err := s.db.QueryRowContext(ctx, `SELECT manifest FROM models WHERE id = ?`, id).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return m, fmt.Errorf("model %q is not installed: %w", id, os.ErrNotExist)
	}
	if err != nil {
		return m, err
	}
	if err := json.Unmarshal([]byte(raw), &m); err != nil {
		return m, err
	}
	return m, m.Validate()
}

func (s *Store) Blob(hash string) (string, error) {
	if !manifest.ValidDigest(hash) {
		return "", errors.New("invalid artifact hash")
	}
	return filepath.Join(s.root, "blobs", "sha256", hash), nil
}

func (s *Store) Install(ctx context.Context, m manifest.Manifest, local string) error {
	return s.install(ctx, m, []string{local}, nil)
}

// Pull downloads and installs a pinned artifact. report is optional and runs
// synchronously while the artifact lock is held.
func (s *Store) Pull(ctx context.Context, m manifest.Manifest, report func(PullProgress)) error {
	return s.install(ctx, m, nil, report)
}

func (s *Store) InstallVision(ctx context.Context, m manifest.Manifest, model, projector string) error {
	return s.install(ctx, m, []string{model, projector}, nil)
}

func (s *Store) install(ctx context.Context, m manifest.Manifest, local []string, report func(PullProgress)) error {
	if err := m.Validate(); err != nil {
		return err
	}
	raw, err := json.Marshal(m)
	if err != nil {
		return err
	}
	var registered string
	err = s.db.QueryRowContext(ctx, `SELECT manifest FROM models WHERE id = ?`, m.ID).Scan(&registered)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	if err == nil && registered != string(raw) {
		return fmt.Errorf("model ID %q already refers to another manifest", m.ID)
	}
	assets := []manifest.Artifact{m.Artifact}
	if m.Projector != nil {
		assets = append(assets, *m.Projector)
	}
	if local != nil && len(local) != len(assets) {
		return errors.New("import requires one local file for each manifest artifact")
	}
	var completed int64
	for i, a := range assets {
		var source string
		if local != nil {
			source = local[i]
		}
		progress := report
		if report != nil && len(assets) > 1 {
			progress = func(p PullProgress) {
				p.Total = m.TotalBytes()
				p.Received += completed
				if i < len(assets)-1 {
					p.Stage = PullDownloading
				}
				report(p)
			}
		}
		if err := s.installBlob(ctx, a, source, progress); err != nil {
			if i == 1 {
				return fmt.Errorf("projector: %w", err)
			}
			return err
		}
		completed += a.Bytes
	}
	// The ID may have been registered by another process during the transfer.
	result, err := s.db.ExecContext(ctx, `INSERT INTO models (id,manifest) VALUES (?,?)
		ON CONFLICT(id) DO UPDATE SET manifest = excluded.manifest WHERE models.manifest = excluded.manifest`, m.ID, string(raw))
	if err != nil {
		return err
	}
	count, err := result.RowsAffected()
	if err == nil && count == 0 {
		return fmt.Errorf("model ID %q already refers to another manifest", m.ID)
	}
	return err
}

func (s *Store) installBlob(ctx context.Context, a manifest.Artifact, local string, report func(PullProgress)) error {
	path, err := s.Blob(a.SHA256)
	if err != nil {
		return err
	}
	lock := flock.New(path + ".lock")
	locked, err := lock.TryLockContext(ctx, 100*time.Millisecond)
	if err != nil {
		return err
	}
	if !locked {
		return ctx.Err()
	}
	defer lock.Close()

	if err := verify(ctx, path, a); err != nil {
		if !errors.Is(err, os.ErrNotExist) && !errors.Is(err, errArtifactContent) {
			return fmt.Errorf("cached artifact failed verification: %w", err)
		}
		partial := path + ".part"
		needed := uint64(a.Bytes)
		if local == "" {
			if a.URL == "" {
				return errors.New("manifest has no download URL; import a local file")
			}
			if info, err := os.Stat(partial); err == nil {
				if !info.Mode().IsRegular() || info.Size() > a.Bytes {
					return errors.New("invalid partial artifact on disk")
				}
				needed -= uint64(info.Size())
			}
		}
		profile := hardware.Detect(s.root)
		if profile.DiskAvailable != nil && *profile.DiskAvailable < needed {
			return fmt.Errorf("not enough space for the artifact: %d bytes needed, %d available", needed, *profile.DiskAvailable)
		}
		if local == "" {
			client := downloadClient()
			defer client.CloseIdleConnections()
			if err := fetch(ctx, client, a, partial, report); err != nil {
				return err
			}
		} else if err := copyLocal(ctx, local, partial, a.Bytes); err != nil {
			return err
		}
		if report != nil {
			report(PullProgress{Stage: PullVerifying, Received: a.Bytes, Total: a.Bytes})
		}
		if err := verify(ctx, partial, a); err != nil {
			if ctx.Err() == nil {
				_ = os.Remove(partial)
			}
			return fmt.Errorf("artifact verification: %w", err)
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := os.Rename(partial, path); err != nil {
			return err
		}
	} else if report != nil {
		report(PullProgress{Stage: PullCached, Received: a.Bytes, Total: a.Bytes})
	}
	return nil
}

type cancellableReader struct {
	ctx    context.Context
	reader io.Reader
}

func (r cancellableReader) Read(p []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	return r.reader.Read(p)
}

func copyLocal(ctx context.Context, source, target string, size int64) error {
	in, err := os.Open(source)
	if err != nil {
		return err
	}
	defer in.Close()
	info, err := in.Stat()
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() || info.Size() != size {
		return errors.New("local artifact must be a regular file of the declared size")
	}
	temp, err := os.CreateTemp(filepath.Dir(target), ".import-")
	if err != nil {
		return err
	}
	defer os.Remove(temp.Name())
	defer temp.Close()
	n, err := io.Copy(temp, io.LimitReader(cancellableReader{ctx, in}, size+1))
	if err != nil {
		return err
	}
	if n != size {
		return errors.New("local artifact size changed during import")
	}
	if err := temp.Sync(); err != nil {
		return err
	}
	if err := temp.Close(); err != nil {
		return err
	}
	return os.Rename(temp.Name(), target)
}

func verify(ctx context.Context, path string, a manifest.Artifact) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	in, err := os.Open(path)
	if err != nil {
		return err
	}
	defer in.Close()
	info, err := in.Stat()
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return errors.New("artifact must be a regular file")
	}
	if info.Size() != a.Bytes {
		return fmt.Errorf("%w: unexpected file size", errArtifactContent)
	}
	var magic [4]byte
	if _, err := io.ReadFull(in, magic[:]); err != nil {
		return err
	}
	if string(magic[:]) != "GGUF" {
		return fmt.Errorf("%w: expected a GGUF header", errArtifactContent)
	}
	hash := sha256.New()
	hash.Write(magic[:])
	n, err := io.Copy(hash, io.LimitReader(cancellableReader{ctx, in}, a.Bytes-3))
	if err != nil {
		return err
	}
	if n+4 != a.Bytes || hex.EncodeToString(hash.Sum(nil)) != a.SHA256 {
		return fmt.Errorf("%w: SHA-256 checksum mismatch", errArtifactContent)
	}
	return nil
}
