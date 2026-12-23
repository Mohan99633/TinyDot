package server

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"io/fs"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/Mohan99633/TinyDot/internal/backend"
	"github.com/Mohan99633/TinyDot/internal/catalog"
	"github.com/Mohan99633/TinyDot/internal/core"
	"github.com/Mohan99633/TinyDot/internal/hardware"
	"github.com/Mohan99633/TinyDot/internal/registry"
)

type Options struct {
	OCR                       backend.OCRWorker
	ESpeakSpeechAvailable     bool
	PiperSpeechAvailable      bool
	Host                      string
	Port                      string
	AllowedHost               string
	AllowRemote               bool
	Password                  string
	Version                   string
	BackendAvailable          bool
	Speaker                   backend.SpeechWorker
	Transcribers              backend.TranscriptionModels
	CompressedAudioAvailable  bool
	CompressedSpeechAvailable bool
}

func localhost(name string) bool {
	if strings.EqualFold(name, "localhost") {
		return true
	}
	ip := net.ParseIP(name)
	return ip != nil && ip.IsLoopback()
}

func (o Options) Validate() error {
	if localhost(o.Host) {
		return nil
	}
	parsed, err := url.Parse("https://" + o.AllowedHost)
	if !o.AllowRemote || len(o.Password) < 16 || err != nil || parsed.Hostname() == "" ||
		parsed.Hostname() != o.AllowedHost || parsed.User != nil || parsed.Path != "" ||
		parsed.RawQuery != "" || parsed.Fragment != "" || strings.Contains(o.AllowedHost, "*") {
		return errors.New("non-loopback binding requires --allow-remote, an exact --allowed-host, and TINYDOT_PASSWORD (at least 16 characters)")
	}
	return nil
}

func Handler(runtime core.Runtime, assets fs.FS, options Options) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v1/health", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 200, map[string]any{"status": "ready", "version": options.Version, "inferenceAvailable": options.BackendAvailable, "embeddingsAvailable": runtime.EmbeddingsAvailable(), "rerankingAvailable": runtime.RerankingAvailable(), "visionAvailable": runtime.VisionAvailable(), "ocrAvailable": options.OCR != nil, "speechAvailable": options.Speaker != nil, "espeakSpeechAvailable": options.ESpeakSpeechAvailable, "piperSpeechAvailable": options.PiperSpeechAvailable, "transcriptionAvailable": options.Transcribers.PocketSphinx != nil || options.Transcribers.Whisper != nil, "pocketSphinxAvailable": options.Transcribers.PocketSphinx != nil, "whisperAvailable": options.Transcribers.Whisper != nil, "compressedAudioAvailable": options.CompressedAudioAvailable, "compressedSpeechAvailable": options.CompressedSpeechAvailable})
	})
	mux.HandleFunc("GET /api/v1/hardware", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 200, hardware.Detect(runtime.DataDir))
	})
	mux.HandleFunc("GET /api/v1/catalog", func(w http.ResponseWriter, r *http.Request) {
		entries, err := catalog.List()
		if err != nil {
			failure(w, 500, "could not read model catalog")
			return
		}
		writeJSON(w, 200, entries)
	})
	mux.HandleFunc("GET /api/v1/models", func(w http.ResponseWriter, r *http.Request) {
		result, err := runtime.Store.List(r.Context())
		if err != nil {
			failure(w, 500, "could not list installed models")
			return
		}
		writeJSON(w, 200, result)
	})
	if runtime.Store != nil {
		mux.HandleFunc("POST /api/v1/models/pull", pullHandler(runtime.Store.Pull))
		mux.HandleFunc("DELETE /api/v1/models/resident", unloadHandler(runtime))
		mux.HandleFunc("GET /v1/models", openAIListModels(runtime.Store))
		mux.HandleFunc("GET /v1/models/{model}", openAIGetModel(runtime.Store))
		mux.HandleFunc("POST /v1/completions", openAICompletions(runtime))
		mux.HandleFunc("POST /v1/chat/completions", openAIChatCompletions(runtime))
		mux.HandleFunc("POST /v1/embeddings", openAIEmbeddings(runtime))
		mux.HandleFunc("POST /v1/rerank", rerankHandler(runtime))
		mux.HandleFunc("POST /api/v1/vision", visionHandler(runtime))
		mux.HandleFunc("POST /api/v1/pipelines/retrieval", retrievalHandler(runtime))
		registerSavedPipelines(mux, runtime)
		mux.HandleFunc("POST /api/v1/pipelines/{id}/scan", scannedRetrievalHandler(runtime, options.OCR))
		mux.HandleFunc("POST /api/v1/pipelines/{id}/voice", spokenRetrievalHandler(runtime, options.Transcribers))
	}
	mux.HandleFunc("GET /api/v1/registry/search", func(w http.ResponseWriter, r *http.Request) {
		query := strings.TrimSpace(r.URL.Query().Get("q"))
		if len(query) < 2 || len(query) > 128 {
			failure(w, 400, "search requires 2–128 bytes")
			return
		}
		result, err := registry.Search(r.Context(), query)
		if err != nil {
			failure(w, 502, err.Error())
			return
		}
		writeJSON(w, 200, result)
	})
	mux.HandleFunc("POST /api/v1/generate", generateHandler(runtime))
	mux.HandleFunc("POST /api/v1/generate/stream", streamGenerationHandler(runtime))
	mux.HandleFunc("POST /api/v1/audio/speech", speechHandler(options.Speaker))
	mux.HandleFunc("POST /api/v1/audio/transcriptions", transcriptionHandler(options.Transcribers))
	mux.HandleFunc("POST /api/v1/ocr", ocrHandler(options.OCR))
	mux.HandleFunc("POST /v1/audio/speech", openAISpeech(options.Speaker))
	mux.HandleFunc("POST /v1/audio/transcriptions", openAITranscription(options.Transcribers))
	mux.HandleFunc("/v1/", func(w http.ResponseWriter, r *http.Request) {
		openAIFailure(w, 404, "unknown compatible API route or method")
	})
	mux.HandleFunc("/api/", func(w http.ResponseWriter, r *http.Request) { failure(w, 404, "unknown API route or method") })
	files := http.FileServerFS(assets)
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			w.Header().Set("Allow", "GET, HEAD")
			failure(w, http.StatusMethodNotAllowed, "method not allowed")
			return
		}
		files.ServeHTTP(w, r)
	})
	return protect(mux, options)
}

func protect(next http.Handler, o Options) http.Handler {
	password := sha256.Sum256([]byte(o.Password))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Content-Security-Policy", "default-src 'self'; media-src 'self' blob:; object-src 'none'; base-uri 'none'; frame-ancestors 'none'; form-action 'self'")
		compatible := strings.HasPrefix(r.URL.Path, "/v1/")
		reject := failure
		if compatible {
			reject = openAIFailure
		}
		if compatible || strings.HasPrefix(r.URL.Path, "/api/") {
			w.Header().Set("Cache-Control", "no-store")
		}
		host := r.Host
		if h, _, err := net.SplitHostPort(host); err == nil {
			host = h
		}
		host = strings.TrimPrefix(strings.TrimSuffix(host, "]"), "[")
		if !localhost(host) && (localhost(o.Host) || !strings.EqualFold(host, o.AllowedHost)) {
			reject(w, 403, "unrecognized HTTP Host")
			return
		}
		if origin := r.Header.Get("Origin"); origin != "" {
			u, err := url.Parse(origin)
			if err != nil || (u.Scheme != "http" && u.Scheme != "https") || !strings.EqualFold(u.Host, r.Host) || u.User != nil || u.Path != "" || u.RawQuery != "" || u.Fragment != "" {
				reject(w, 403, "cross-origin request denied")
				return
			}
		}
		if site := r.Header.Get("Sec-Fetch-Site"); site == "cross-site" || site == "same-site" {
			reject(w, 403, "cross-origin browser request denied")
			return
		}
		if !localhost(o.Host) {
			user, secret, ok := r.BasicAuth()
			provided := sha256.Sum256([]byte(secret))
			authorized := ok && user == "tinydot" && subtle.ConstantTimeCompare(password[:], provided[:]) == 1
			if !authorized && compatible {
				scheme, token, found := strings.Cut(r.Header.Get("Authorization"), " ")
				digest := sha256.Sum256([]byte(token))
				authorized = found && strings.EqualFold(scheme, "Bearer") && subtle.ConstantTimeCompare(password[:], digest[:]) == 1
			}
			if !authorized {
				w.Header().Set("WWW-Authenticate", `Basic realm="TinyDot", charset="UTF-8"`)
				if compatible {
					w.Header().Add("WWW-Authenticate", "Bearer")
				}
				reject(w, 401, "authentication required")
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

func Run(ctx context.Context, h http.Handler, o Options) error {
	if err := o.Validate(); err != nil {
		return err
	}
	listener, err := net.Listen("tcp", net.JoinHostPort(o.Host, o.Port))
	if err != nil {
		return err
	}
	srv := &http.Server{Handler: h, ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 15 * time.Second,
		WriteTimeout: 145 * time.Second, IdleTimeout: 30 * time.Second, MaxHeaderBytes: 32 << 10,
		BaseContext: func(net.Listener) context.Context { return ctx }}
	done := make(chan struct{})
	go func() {
		select {
		case <-ctx.Done():
			shutdown, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			if err := srv.Shutdown(shutdown); err != nil {
				_ = srv.Close()
			}
		case <-done:
		}
	}()
	defer close(done)
	slog.Info("TinyDot is listening", "address", listener.Addr().String())
	if err := srv.Serve(listener); !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}
func failure(w http.ResponseWriter, status int, message string) {
	writeJSON(w, status, map[string]string{"error": message})
}
