package artifact

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"time"

	"github.com/Mohan99633/TinyDot/internal/manifest"
)

type PullStage string

const (
	PullDownloading PullStage = "downloading"
	PullVerifying   PullStage = "verifying"
	PullCached      PullStage = "cached"
)

// PullProgress describes the artifact transfer. Reaching Total does not imply
// that the artifact has passed verification or been registered.
type PullProgress struct {
	Stage    PullStage
	Received int64
	Total    int64
}

type downloadWriter struct {
	file     io.Writer
	report   func(PullProgress)
	progress PullProgress
}

func (w *downloadWriter) Write(p []byte) (int, error) {
	n, err := w.file.Write(p)
	if n > 0 {
		w.progress.Received += int64(n)
		w.report(w.progress)
	}
	return n, err
}

func trustedURL(u *url.URL) bool {
	if u.Scheme != "https" || u.User != nil {
		return false
	}
	switch u.Host {
	case "huggingface.co", "hf.co", "cdn-lfs.huggingface.co", "cdn-lfs.hf.co", "cdn-lfs-us-1.hf.co",
		"cdn-lfs-eu-1.hf.co", "cas-bridge.xethub.hf.co", "us.aws.cdn.hf.co", "eu.aws.cdn.hf.co":
		return true
	default:
		return false
	}
}

func downloadClient() *http.Client {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.DisableCompression = true
	transport.ResponseHeaderTimeout = 30 * time.Second
	return &http.Client{
		Transport: transport,
		Timeout:   3 * time.Hour,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 8 || !trustedURL(req.URL) {
				return errors.New("untrusted or excessive artifact redirects")
			}
			req.Header.Del("Referer")
			return nil
		},
	}
}

func fetch(ctx context.Context, client *http.Client, a manifest.Artifact, path string, report func(PullProgress)) error {
	out, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return err
	}
	defer out.Close()
	info, err := out.Stat()
	if err != nil {
		return err
	}
	offset := info.Size()
	if offset == a.Bytes {
		return nil
	}
	if offset > a.Bytes {
		return errors.New("partial artifact is larger than the declared size")
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, a.URL, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Accept-Encoding", "identity")
	if offset > 0 {
		req.Header.Set("Range", "bytes="+strconv.FormatInt(offset, 10)+"-")
	}
	resp, err := client.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		// Errors may embed a signed CDN URL. Keep it out of logs and diagnostics.
		return errors.New("artifact request failed; check network access and the Hugging Face CDN allowlist")
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case http.StatusPartialContent:
		expected := fmt.Sprintf("bytes %d-%d/%d", offset, a.Bytes-1, a.Bytes)
		if resp.Header.Get("Content-Range") != expected {
			return errors.New("artifact server returned an unexpected byte range")
		}
	case http.StatusOK:
		offset = 0
	default:
		return fmt.Errorf("artifact server returned HTTP %d", resp.StatusCode)
	}
	remaining := a.Bytes - offset
	if resp.ContentLength >= 0 && resp.ContentLength != remaining {
		return errors.New("artifact server returned an unexpected content length")
	}
	if err := out.Truncate(offset); err != nil {
		return err
	}
	if _, err := out.Seek(offset, io.SeekStart); err != nil {
		return err
	}
	var destination io.Writer = out
	if report != nil {
		progress := PullProgress{Stage: PullDownloading, Received: offset, Total: a.Bytes}
		report(progress)
		destination = &downloadWriter{file: out, report: report, progress: progress}
	}
	n, err := io.Copy(destination, io.LimitReader(resp.Body, remaining))
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if err != nil {
		return err
	}
	if err := out.Sync(); err != nil {
		return err
	}
	if n != remaining {
		return io.ErrUnexpectedEOF
	}
	var extra [1]byte
	if _, err := io.ReadFull(resp.Body, extra[:]); err != io.EOF {
		_ = out.Truncate(offset)
		return errors.New("artifact body exceeds the declared size or could not be completed")
	}
	return nil
}
