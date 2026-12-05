package backend

import (
	"context"
	"crypto/sha256"
	"fmt"
	"io"
	"os"
	"path/filepath"
)

func verifyPinnedFile(ctx context.Context, path string, size int64, wantSHA string, unavailable error) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() != size {
		return fmt.Errorf("%w: unexpected or missing %s", unavailable, filepath.Base(path))
	}
	file, err := os.Open(path)
	if err != nil {
		return fmt.Errorf("%w: could not read %s", unavailable, filepath.Base(path))
	}
	defer file.Close()
	hash := sha256.New()
	n, err := io.Copy(hash, io.LimitReader(file, size+1))
	if cancel := ctx.Err(); cancel != nil {
		return cancel
	}
	if err != nil || n != size || fmt.Sprintf("%x", hash.Sum(nil)) != wantSHA {
		return fmt.Errorf("%w: SHA-256 verification failed for %s", unavailable, filepath.Base(path))
	}
	return nil
}
