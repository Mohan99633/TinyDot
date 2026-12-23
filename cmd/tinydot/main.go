package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"syscall"
	"time"

	"github.com/Mohan99633/TinyDot/internal/artifact"
	"github.com/Mohan99633/TinyDot/internal/backend"
	"github.com/Mohan99633/TinyDot/internal/catalog"
	"github.com/Mohan99633/TinyDot/internal/core"
	"github.com/Mohan99633/TinyDot/internal/hardware"
	"github.com/Mohan99633/TinyDot/internal/manifest"
	"github.com/Mohan99633/TinyDot/internal/registry"
	"github.com/Mohan99633/TinyDot/internal/server"
	"github.com/Mohan99633/TinyDot/web"
)

var version = "0.0.1-dev"

const help = `TinyDot — All AI. All Local.

  tinydot serve [--host 127.0.0.1] [--port 8080] [--keep-alive 30s] [--optimize exact|auto|low-memory]
  tinydot doctor
  tinydot search QUERY
  tinydot catalog [MODEL]
  tinydot list
  tinydot show MODEL
  tinydot estimate [--optimize exact|auto|low-memory] MODEL
  tinydot validate [--pipeline DEFINITION] MANIFEST [MANIFEST ...]
  tinydot import MANIFEST GGUF [PROJECTOR_GGUF]
  tinydot pull MANIFEST
  tinydot pull --catalog MODEL
  tinydot run [--max-tokens 128] [--optimize exact|auto|low-memory] MODEL PROMPT
  tinydot chat [--max-tokens 128] MODEL MESSAGE
  tinydot unload [--port 8080] [MODEL]
  tinydot speak [--model espeak-ng] [--voice VOICE] [--format wav] TEXT > speech.wav
  tinydot transcribe [--model pocketsphinx] AUDIO
  tinydot ocr IMAGE
  tinydot version

Set TINYDOT_HOME for model data, TINYDOT_LLAMA for llama-completion, and TINYDOT_ESPEAK for eSpeak NG.
Set TINYDOT_LLAMA_SERVER for an opt-in resident CPU worker on Linux when using serve.
Set TINYDOT_LLAMA_EMBEDDING for optional CPU embeddings and reranking when using serve.
Set TINYDOT_LLAMA_MTMD for optional CPU image understanding when using serve.
Set TINYDOT_TESSERACT for optional offline OCR of English text.
Configure TINYDOT_STT_PYTHON for PocketSphinx or TINYDOT_WHISPER_PYTHON and TINYDOT_WHISPER_MODEL_DIR for Whisper.
`

func main() {
	slog.SetDefault(slog.New(slog.NewTextHandler(os.Stderr, nil)))
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx, os.Args[1:]); err != nil && !errors.Is(err, flag.ErrHelp) {
		fmt.Fprintln(os.Stderr, "tinydot:", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, args []string) error {
	if len(args) == 0 {
		fmt.Print(help)
		return nil
	}
	action, args := args[0], args[1:]
	switch action {
	case "help", "--help", "-h":
		fmt.Print(help)
		return nil
	case "version", "--version":
		fmt.Println(version)
		return nil
	case "catalog":
		switch len(args) {
		case 0:
			entries, err := catalog.List()
			if err != nil {
				return err
			}
			for _, entry := range entries {
				m := entry.Manifest
				fmt.Printf("%-48s %-13s %5d MiB  %-8s %s\n", m.ID, entry.Category, (m.TotalBytes()+(1<<20)-1)>>20, m.Quantization, m.License)
			}
			return nil
		case 1:
			m, err := catalog.Lookup(args[0])
			if err != nil {
				return err
			}
			return jsonOutput(m)
		default:
			return errors.New("usage: tinydot catalog [MODEL]")
		}
	case "validate":
		return validateFiles(args, os.Stdout)
	case "unload":
		return unload(ctx, args)
	case "ocr":
		return runOCR(ctx, args)
	case "speak":
		flags := flag.NewFlagSet("speak", flag.ContinueOnError)
		model := flags.String("model", backend.ESpeakModel, "speech model: espeak-ng or piper-amy")
		voice := flags.String("voice", "", "model voice: en-us, en-gb, or amy")
		format := flags.String("format", "wav", "output format: wav, mp3, or flac")
		if err := flags.Parse(args); err != nil {
			return err
		}
		if flags.NArg() != 1 {
			return errors.New("usage: tinydot speak [--model espeak-ng] [--voice VOICE] [--format wav] TEXT > speech.wav")
		}
		speaker, _ := configuredSpeech()
		audio, err := speaker.Synthesize(ctx, backend.SpeechRequest{Text: flags.Arg(0), Model: *model, Voice: *voice, Format: backend.SpeechFormat(*format)})
		if err != nil {
			return err
		}
		_, err = os.Stdout.Write(audio)
		return err
	case "transcribe":
		flags := flag.NewFlagSet("transcribe", flag.ContinueOnError)
		model := flags.String("model", backend.PocketSphinxModel, "transcription model: pocketsphinx or whisper-tiny-en")
		if err := flags.Parse(args); err != nil {
			return err
		}
		if flags.NArg() != 1 {
			return errors.New("usage: tinydot transcribe [--model pocketsphinx] AUDIO")
		}
		models, _ := configuredTranscription()
		worker, err := models.Worker(*model)
		if err != nil {
			return err
		}
		file, err := os.Open(flags.Arg(0))
		if err != nil {
			return err
		}
		defer file.Close()
		info, err := file.Stat()
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() || info.Size() > backend.MaxTranscriptionBytes {
			return errors.New("expected a regular audio file up to 12 MiB")
		}
		audio, err := io.ReadAll(io.LimitReader(file, backend.MaxTranscriptionBytes+1))
		if err != nil {
			return err
		}
		result, err := worker.Transcribe(ctx, audio)
		if err != nil {
			return err
		}
		return jsonOutput(result)
	case "search":
		if len(args) != 1 {
			return errors.New("usage: tinydot search QUERY")
		}
		rows, err := registry.Search(ctx, args[0])
		if err != nil {
			return err
		}
		return jsonOutput(rows)
	case "doctor", "serve", "list", "show", "estimate", "import", "pull", "run", "chat":
	default:
		return fmt.Errorf("unknown command %q; see tinydot help", action)
	}
	data := os.Getenv("TINYDOT_HOME")
	if data == "" {
		dir, err := os.UserConfigDir()
		if err != nil {
			return fmt.Errorf("locate data directory: %w", err)
		}
		data = filepath.Join(dir, "TinyDot")
	}
	data, err := filepath.Abs(data)
	if err != nil {
		return err
	}
	if action == "doctor" {
		return jsonOutput(hardware.Detect(data))
	}

	var options server.Options
	var model manifest.Manifest
	var maxTokens int
	var optimization string
	var keepAlive time.Duration
	switch action {
	case "serve":
		flags := flag.NewFlagSet("serve", flag.ContinueOnError)
		flags.StringVar(&options.Host, "host", "127.0.0.1", "listen address")
		port := flags.Int("port", 8080, "listen port")
		flags.StringVar(&options.AllowedHost, "allowed-host", "", "exact HTTP hostname for remote access")
		flags.BoolVar(&options.AllowRemote, "allow-remote", false, "authorize non-loopback binding")
		flags.DurationVar(&keepAlive, "keep-alive", 30*time.Second, "idle time before unloading the configured resident text worker")
		flags.StringVar(&optimization, "optimize", string(core.OptimizeExact), "CPU optimization profile: exact, auto, or low-memory")
		if err := flags.Parse(args); err != nil {
			return err
		}
		if flags.NArg() != 0 || *port < 1 || *port > 65535 {
			return errors.New("expected a listen port between 1 and 65535 and no positional arguments")
		}
		if keepAlive < time.Second || keepAlive > 10*time.Minute {
			return errors.New("--keep-alive must be between 1s and 10m")
		}
		options.Port = strconv.Itoa(*port)
		options.Password = os.Getenv("TINYDOT_PASSWORD")
		options.Version = version
		if err := options.Validate(); err != nil {
			return err
		}
	case "run", "chat":
		flags := flag.NewFlagSet(action, flag.ContinueOnError)
		flags.IntVar(&maxTokens, "max-tokens", 128, "maximum number of generated tokens (1–512)")
		usage := "usage: tinydot chat [--max-tokens N] MODEL MESSAGE"
		if action == "run" {
			flags.StringVar(&optimization, "optimize", string(core.OptimizeExact), "CPU optimization profile: exact, auto, or low-memory")
			usage = "usage: tinydot run [--max-tokens N] [--optimize PROFILE] MODEL PROMPT"
		}
		if err := flags.Parse(args); err != nil {
			return err
		}
		args = flags.Args()
		if len(args) != 2 {
			return errors.New(usage)
		}
	case "estimate":
		flags := flag.NewFlagSet("estimate", flag.ContinueOnError)
		flags.StringVar(&optimization, "optimize", "", "CPU optimization profile: exact, auto, or low-memory")
		if err := flags.Parse(args); err != nil {
			return err
		}
		args = flags.Args()
		if len(args) != 1 {
			return errors.New("usage: tinydot estimate [--optimize PROFILE] MODEL")
		}
	case "show":
		if len(args) != 1 {
			return errors.New("usage: tinydot show MODEL")
		}
	case "pull":
		if len(args) == 2 && args[0] == "--catalog" {
			model, err = catalog.Lookup(args[1])
			if err != nil {
				return err
			}
		} else if len(args) != 1 || args[0] == "--catalog" {
			return errors.New("usage: tinydot pull MANIFEST | tinydot pull --catalog MODEL")
		}
	case "import":
		if len(args) < 2 || len(args) > 3 {
			return errors.New("usage: tinydot import MANIFEST GGUF [PROJECTOR_GGUF]")
		}
	case "list":
		if len(args) != 0 {
			return errors.New("usage: tinydot list")
		}
	}
	profile := core.TextOptimization(optimization)
	if (action == "run" || action == "serve" || optimization != "") && !profile.Valid() {
		return errors.New("--optimize must be exact, auto, or low-memory")
	}
	store, err := artifact.Open(data)
	if err != nil {
		return fmt.Errorf("open model storage: %w", err)
	}
	defer store.Close()
	switch action {
	case "list":
		rows, err := store.List(ctx)
		if err != nil {
			return err
		}
		return jsonOutput(rows)
	case "show":
		model, err := store.Model(ctx, args[0])
		if err != nil {
			return err
		}
		return jsonOutput(model)
	case "estimate":
		runtime := core.NewRuntime(store, nil, data)
		if optimization != "" {
			plan, err := runtime.PlanText(ctx, args[0], profile)
			if err != nil {
				return err
			}
			return jsonOutput(plan)
		}
		estimate, err := runtime.EstimateText(ctx, args[0])
		if err != nil {
			return err
		}
		return jsonOutput(estimate)
	case "import", "pull":
		if model.ID == "" {
			input, err := os.Open(args[0])
			if err != nil {
				return err
			}
			defer input.Close()
			model, err = manifest.Read(input)
			if err != nil {
				return err
			}
		}
		if action == "import" && len(args) == 3 {
			err = store.InstallVision(ctx, model, args[1], args[2])
		} else if action == "import" {
			err = store.Install(ctx, model, args[1])
		} else {
			err = store.Pull(ctx, model, pullReporter(os.Stderr))
		}
		if err != nil {
			if action == "pull" && errors.Is(err, context.Canceled) {
				return fmt.Errorf("pull canceled; rerun the same command to resume: %w", err)
			}
			return err
		}
		fmt.Fprintln(os.Stderr, "Installed", model.ID)
		return nil
	}
	worker := backend.NewLlama(os.Getenv("TINYDOT_LLAMA"))
	if action == "serve" {
		var textWorker backend.TextWorker = worker
		options.BackendAvailable = worker.Available()
		if executable := os.Getenv("TINYDOT_LLAMA_SERVER"); executable != "" {
			resident, closeWorker, err := backend.NewResidentLlama(executable, keepAlive)
			if err != nil {
				return err
			}
			defer closeWorker()
			textWorker = resident
			options.BackendAvailable = true
		}
		speaker, compressed := configuredSpeech()
		options.ESpeakSpeechAvailable = speaker.ESpeak != nil
		options.PiperSpeechAvailable = speaker.Piper != nil
		if options.ESpeakSpeechAvailable || options.PiperSpeechAvailable {
			options.Speaker = speaker
			options.CompressedSpeechAvailable = compressed
		}
		options.Transcribers, options.CompressedAudioAvailable = configuredTranscription()
		if ocr := backend.NewTesseract(os.Getenv("TINYDOT_TESSERACT")); ocr.Available() {
			options.OCR = ocr
		}
		runtime := core.NewRuntime(store, textWorker, data).WithTextOptimization(profile)
		if embedder := backend.NewLlamaEmbedding(os.Getenv("TINYDOT_LLAMA_EMBEDDING")); embedder.Available() {
			runtime = runtime.WithEmbeddingWorker(embedder).WithRerankWorker(embedder)
		}
		if vision := backend.NewLlamaVision(os.Getenv("TINYDOT_LLAMA_MTMD")); vision.Available() {
			runtime = runtime.WithVisionWorker(vision)
		}
		return server.Run(ctx, server.Handler(runtime, web.Assets(), options), options)
	}
	runtime := core.NewRuntime(store, worker, data)
	var output string
	switch {
	case action == "chat":
		result, chatErr := runtime.Chat(ctx, args[0], []core.ChatMessage{{Role: "user", Content: args[1]}}, maxTokens, nil)
		output, err = result.Text, chatErr
	case profile == core.OptimizeExact:
		output, err = runtime.Generate(ctx, args[0], args[1], maxTokens)
	default:
		output, err = runtime.GenerateOptimizedText(ctx, args[0], args[1], maxTokens, profile, func(plan core.TextPlan) {
			fmt.Fprintf(os.Stderr, "Optimization %s selected %s (%q) for %s: %s. Estimated RAM %d bytes.\n",
				plan.Optimization, plan.Estimate.Model, plan.Quantization, plan.RequestedModel, plan.Reason, plan.Estimate.EstimatedBytes)
		})
	}
	if err != nil {
		return err
	}
	fmt.Println(output)
	return nil
}

func configuredSpeech() (backend.SpeechModels, bool) {
	ffmpeg := os.Getenv("TINYDOT_FFMPEG")
	espeak := backend.NewESpeak(os.Getenv("TINYDOT_ESPEAK"), ffmpeg)
	piper := backend.NewPiper(os.Getenv("TINYDOT_PIPER_PYTHON"), os.Getenv("TINYDOT_PIPER_MODEL_DIR"), ffmpeg)
	var models backend.SpeechModels
	if espeak.Available() {
		models.ESpeak = espeak
	}
	if piper.Available() {
		models.Piper = piper
	}
	return models, espeak.CompressedSpeechAvailable() || piper.CompressedSpeechAvailable()
}

func configuredTranscription() (backend.TranscriptionModels, bool) {
	ffmpeg := os.Getenv("TINYDOT_FFMPEG")
	pocket := backend.NewPocketSphinx(os.Getenv("TINYDOT_STT_PYTHON"), ffmpeg)
	whisper := backend.NewWhisperTinyEN(os.Getenv("TINYDOT_WHISPER_PYTHON"), os.Getenv("TINYDOT_WHISPER_MODEL_DIR"), ffmpeg)
	var models backend.TranscriptionModels
	if pocket.Available() {
		models.PocketSphinx = pocket
	}
	if whisper.Available() {
		models.Whisper = whisper
	}
	return models, pocket.CompressedAudioAvailable() || whisper.CompressedAudioAvailable()
}

func jsonOutput(value any) error {
	encoder := json.NewEncoder(os.Stdout)
	encoder.SetIndent("", "  ")
	return encoder.Encode(value)
}
