package server

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"strconv"

	"github.com/Mohan99633/TinyDot/internal/backend"
)

type openAIError struct {
	Message string  `json:"message"`
	Type    string  `json:"type"`
	Param   *string `json:"param"`
	Code    *string `json:"code"`
}

func openAIFailure(w http.ResponseWriter, status int, message string) {
	writeJSON(w, status, openAIErrorBody(status, message))
}

func openAIErrorBody(status int, message string) map[string]openAIError {
	kind := "invalid_request_error"
	switch {
	case status == http.StatusUnauthorized:
		kind = "authentication_error"
	case status == http.StatusTooManyRequests:
		kind = "rate_limit_error"
	case status >= 500:
		kind = "server_error"
	}
	return map[string]openAIError{"error": {Message: message, Type: kind}}
}

func openAIWorkerFailure(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, backend.ErrInvalidRequest):
		openAIFailure(w, 400, err.Error())
	case errors.Is(err, backend.ErrBusy):
		openAIFailure(w, 429, err.Error())
	case errors.Is(err, backend.ErrSpeechUnavailable), errors.Is(err, backend.ErrPiperUnavailable), errors.Is(err, backend.ErrSpeechEncoderUnavailable), errors.Is(err, backend.ErrTranscriberUnavailable), errors.Is(err, backend.ErrWhisperUnavailable), errors.Is(err, backend.ErrAudioDecoderUnavailable):
		openAIFailure(w, 503, err.Error())
	case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
		openAIFailure(w, 504, "audio request canceled or timed out")
	default:
		openAIFailure(w, 502, "local audio worker failed; check its installation")
	}
}

func openAISpeech(speaker backend.SpeechWorker) http.HandlerFunc {
	if speaker == nil {
		speaker = backend.SpeechModels{}
	}
	return func(w http.ResponseWriter, r *http.Request) {
		contentType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
		if err != nil || contentType != "application/json" {
			openAIFailure(w, 415, "expected application/json")
			return
		}
		var request struct {
			Model        string   `json:"model"`
			Input        string   `json:"input"`
			Voice        string   `json:"voice"`
			Format       string   `json:"response_format"`
			StreamFormat string   `json:"stream_format"`
			Speed        *float64 `json:"speed"`
		}
		r.Body = http.MaxBytesReader(w, r.Body, 32<<10)
		decoder := json.NewDecoder(r.Body)
		decoder.DisallowUnknownFields()
		err = decoder.Decode(&request)
		if err == nil {
			if next := decoder.Decode(new(any)); next != io.EOF {
				err = next
				if err == nil {
					err = errors.New("multiple JSON values")
				}
			}
		}
		if err != nil {
			var sizeError *http.MaxBytesError
			if errors.As(err, &sizeError) {
				openAIFailure(w, 413, "speech request exceeds 32 KiB")
				return
			}
			openAIFailure(w, 400, "expected one supported speech request")
			return
		}
		switch request.Model {
		case backend.ESpeakModel:
			if request.Voice != "en-us" && request.Voice != "en-gb" {
				openAIFailure(w, 400, "eSpeak NG voice must be en-us or en-gb")
				return
			}
		case backend.PiperAmyModel:
			if request.Voice != "amy" {
				openAIFailure(w, 400, "Piper Amy voice must be amy")
				return
			}
		default:
			openAIFailure(w, 400, "speech model must be espeak-ng or piper-amy")
			return
		}
		format := backend.SpeechFormat(request.Format)
		mediaType := format.MediaType()
		if mediaType == "" ||
			(request.StreamFormat != "" && request.StreamFormat != "audio") ||
			(request.Speed != nil && *request.Speed != 1) {
			openAIFailure(w, 400, "speech supports WAV, MP3, or FLAC output at normal speed")
			return
		}
		audio, err := speaker.Synthesize(r.Context(), backend.SpeechRequest{Text: request.Input, Model: request.Model, Voice: request.Voice, Format: format})
		if err != nil {
			openAIWorkerFailure(w, err)
			return
		}
		w.Header().Set("Content-Type", mediaType)
		_, _ = w.Write(audio)
	}
}

var errAudioTooLarge = errors.New("audio exceeds 12 MiB")

func readTranscription(w http.ResponseWriter, r *http.Request) ([]byte, map[string]string, error) {
	// Bound both the file and multipart overhead without creating upload files on disk.
	const maxRequestBytes = backend.MaxTranscriptionBytes + (64 << 10)
	if r.ContentLength > maxRequestBytes {
		return nil, nil, errAudioTooLarge
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxRequestBytes)
	parts, err := r.MultipartReader()
	if err != nil {
		return nil, nil, err
	}
	var audio []byte
	fields := make(map[string]string, 4)
	for {
		part, err := parts.NextRawPart()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, nil, err
		}
		name := part.FormName()
		switch name {
		case "file":
			if audio != nil || part.FileName() == "" {
				return nil, nil, errors.New("expected exactly one file")
			}
			audio, err = io.ReadAll(io.LimitReader(part, backend.MaxTranscriptionBytes+1))
			if err != nil {
				return nil, nil, err
			}
			if len(audio) > backend.MaxTranscriptionBytes {
				return nil, nil, errAudioTooLarge
			}
		case "model", "response_format", "language", "temperature":
			if _, found := fields[name]; found || part.FileName() != "" {
				return nil, nil, errors.New("duplicate or invalid transcription field")
			}
			value, err := io.ReadAll(io.LimitReader(part, 129))
			if err != nil {
				return nil, nil, err
			}
			if len(value) > 128 {
				return nil, nil, errors.New("transcription field exceeds 128 bytes")
			}
			fields[name] = string(value)
		default:
			return nil, nil, errors.New("unsupported transcription field")
		}
		if err := part.Close(); err != nil {
			return nil, nil, err
		}
	}
	if len(audio) == 0 {
		return nil, nil, errors.New("missing audio file")
	}
	if fields["model"] == "" {
		return nil, nil, errors.New("transcription model is required")
	}
	if format := fields["response_format"]; format != "" && format != "json" && format != "text" {
		return nil, nil, errors.New("response_format must be json or text")
	}
	if language := fields["language"]; language != "" && language != "en" {
		return nil, nil, errors.New("language must be en")
	}
	if raw := fields["temperature"]; raw != "" {
		value, err := strconv.ParseFloat(raw, 64)
		if err != nil || value != 0 {
			return nil, nil, errors.New("temperature must be zero")
		}
	}
	return audio, fields, nil
}

func openAITranscription(models backend.TranscriptionModels) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		contentType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
		if err != nil || contentType != "multipart/form-data" {
			openAIFailure(w, 415, "expected multipart/form-data")
			return
		}
		audio, fields, err := readTranscription(w, r)
		if err != nil {
			var sizeError *http.MaxBytesError
			switch {
			case errors.Is(err, errAudioTooLarge), errors.As(err, &sizeError):
				openAIFailure(w, 413, "audio exceeds 12 MiB or multipart overhead limit")
			default:
				openAIFailure(w, 400, "expected a supported audio file, a model, and supported transcription options")
			}
			return
		}
		worker, err := models.Worker(fields["model"])
		if err != nil {
			openAIWorkerFailure(w, err)
			return
		}
		result, err := worker.Transcribe(r.Context(), audio)
		if err != nil {
			openAIWorkerFailure(w, err)
			return
		}
		if fields["response_format"] == "text" {
			w.Header().Set("Content-Type", "text/plain; charset=utf-8")
			_, _ = io.WriteString(w, result.Text)
			return
		}
		writeJSON(w, 200, result)
	}
}
