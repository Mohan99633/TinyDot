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

	"github.com/Mohan99633/TinyDot/internal/artifact"
	"github.com/Mohan99633/TinyDot/internal/backend"
	"github.com/Mohan99633/TinyDot/internal/core"
	"github.com/Mohan99633/TinyDot/internal/hardware"
	"github.com/Mohan99633/TinyDot/internal/manifest"
	"github.com/Mohan99633/TinyDot/internal/registry"
	"github.com/Mohan99633/TinyDot/internal/server"
	"github.com/Mohan99633/TinyDot/web"
)

const version = "0.0.1-dev"

const help = `TinyDot — All AI. All Local.

  tinydot serve [--host 127.0.0.1] [--port 8080]
  tinydot doctor
  tinydot search QUERY
  tinydot list
  tinydot show MODEL
  tinydot import MANIFEST GGUF
  tinydot pull MANIFEST
  tinydot run [--max-tokens 128] MODEL PROMPT
  tinydot speak [--model espeak-ng] [--voice VOICE] [--format wav] TEXT > speech.wav
  tinydot transcribe [--model pocketsphinx] AUDIO
  tinydot version

Set TINYDOT_HOME for model data, TINYDOT_LLAMA for llama-completion, and TINYDOT_ESPEAK for eSpeak NG.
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
	case "doctor", "serve", "list", "show", "import", "pull", "run":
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
	var maxTokens int
	switch action {
	case "serve":
		flags := flag.NewFlagSet("serve", flag.ContinueOnError)
		flags.StringVar(&options.Host, "host", "127.0.0.1", "listen address")
		port := flags.Int("port", 8080, "listen port")
		flags.StringVar(&options.AllowedHost, "allowed-host", "", "exact HTTP hostname for remote access")
		flags.BoolVar(&options.AllowRemote, "allow-remote", false, "authorize non-loopback binding")
		if err := flags.Parse(args); err != nil {
			return err
		}
		if flags.NArg() != 0 || *port < 1 || *port > 65535 {
			return errors.New("expected a listen port between 1 and 65535 and no positional arguments")
		}
		options.Port = strconv.Itoa(*port)
		options.Password = os.Getenv("TINYDOT_PASSWORD")
		options.Version = version
		if err := options.Validate(); err != nil {
			return err
		}
	case "run":
		flags := flag.NewFlagSet("run", flag.ContinueOnError)
		flags.IntVar(&maxTokens, "max-tokens", 128, "maximum number of generated tokens (1–512)")
		if err := flags.Parse(args); err != nil {
			return err
		}
		args = flags.Args()
		if len(args) != 2 {
			return errors.New("usage: tinydot run [--max-tokens N] MODEL PROMPT")
		}
	case "show", "pull":
		if len(args) != 1 {
			return fmt.Errorf("usage: tinydot %s %s", action, map[string]string{"show": "MODEL", "pull": "MANIFEST"}[action])
		}
	case "import":
		if len(args) != 2 {
			return errors.New("usage: tinydot import MANIFEST GGUF")
		}
	case "list":
		if len(args) != 0 {
			return errors.New("usage: tinydot list")
		}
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
	case "import", "pull":
		input, err := os.Open(args[0])
		if err != nil {
			return err
		}
		defer input.Close()
		model, err := manifest.Read(input)
		if err != nil {
			return err
		}
		var local string
		if action == "import" {
			local = args[1]
		}
		if err := store.Install(ctx, model, local); err != nil {
			return err
		}
		fmt.Fprintln(os.Stderr, "Installed", model.ID)
		return nil
	}
	worker := backend.NewLlama(os.Getenv("TINYDOT_LLAMA"))
	runtime := core.Runtime{Store: store, Worker: worker, DataDir: data}
	if action == "serve" {
		options.BackendAvailable = worker.Available()
		speaker, compressed := configuredSpeech()
		options.ESpeakSpeechAvailable = speaker.ESpeak != nil
		options.PiperSpeechAvailable = speaker.Piper != nil
		if options.ESpeakSpeechAvailable || options.PiperSpeechAvailable {
			options.Speaker = speaker
			options.CompressedSpeechAvailable = compressed
		}
		options.Transcribers, options.CompressedAudioAvailable = configuredTranscription()
		return server.Run(ctx, server.Handler(runtime, web.Assets(), options), options)
	}
	output, err := runtime.Generate(ctx, args[0], args[1], maxTokens)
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
