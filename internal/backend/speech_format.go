package backend

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os/exec"
	"path/filepath"
	"strconv"
	"time"
)

type SpeechFormat string

const (
	SpeechWAV  SpeechFormat = "wav"
	SpeechMP3  SpeechFormat = "mp3"
	SpeechFLAC SpeechFormat = "flac"
)

var ErrSpeechEncoderUnavailable = errors.New("MP3 and FLAC speech output require FFmpeg; set TINYDOT_FFMPEG or use WAV")

func (f SpeechFormat) MediaType() string {
	switch f {
	case "", SpeechWAV:
		return "audio/wav"
	case SpeechMP3:
		return "audio/mpeg"
	case SpeechFLAC:
		return "audio/flac"
	default:
		return ""
	}
}

func encodeSpeech(ctx context.Context, executable, dir string, wav []byte, format SpeechFormat) ([]byte, error) {
	encoder := "flac"
	if format == SpeechMP3 {
		encoder = "libmp3lame"
	}
	output := filepath.Join(dir, "encoded."+string(format))
	// The seekable output lets FFmpeg backfill duration and stream metadata for playback.
	cmd := exec.CommandContext(ctx, executable, "-hide_banner", "-loglevel", "error", "-nostdin", "-xerror",
		"-protocol_whitelist", "pipe", "-codec_whitelist", "pcm_s16le", "-f", "wav", "-i", "pipe:0",
		"-map", "0:a:0", "-c:a", encoder, "-threads", "1", "-f", string(format),
		"-fs", strconv.Itoa(maxSpeechOutput+1), output)
	cmd.Dir = dir
	cmd.Env = workerEnv()
	cmd.WaitDelay = 2 * time.Second
	cmd.Stdin = bytes.NewReader(wav)
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, fmt.Errorf("FFmpeg could not encode %s speech: %w", format, err)
	}
	audio, err := readSpeechFile(output)
	if err != nil {
		return nil, err
	}
	if inputAudioFormat(audio) != string(format) {
		return nil, errors.New("FFmpeg returned audio in an unexpected format")
	}
	return audio, nil
}
