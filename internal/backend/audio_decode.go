package backend

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"time"
)

// Mono, signed 16-bit PCM at 16 kHz for at most 60 seconds.
const maxDecodedAudio = 60 * 16000 * 2

var ErrAudioDecoderUnavailable = errors.New("compressed audio requires FFmpeg; set TINYDOT_FFMPEG or use PCM WAV")

func inputAudioFormat(audio []byte) string {
	if len(audio) < 4 {
		return ""
	}
	switch {
	case len(audio) >= 44 && string(audio[:4]) == "RIFF" && string(audio[8:12]) == "WAVE":
		return "wav"
	case string(audio[:4]) == "fLaC":
		return "flac"
	case string(audio[:4]) == "OggS":
		return "ogg"
	case string(audio[:3]) == "ID3":
		return "mp3"
	// MPEG audio frame sync with Layer III and a defined MPEG version.
	case audio[0] == 0xff && audio[1]&0xe6 == 0xe2 && audio[1]&0x18 != 0x08:
		return "mp3"
	default:
		return ""
	}
}

func decodeCompressedAudio(ctx context.Context, executable, dir, format string, audio []byte) ([]byte, error) {
	// Decode slightly past the limit so long recordings can be rejected instead of silently truncated.
	cmd := exec.CommandContext(ctx, executable, "-hide_banner", "-loglevel", "error", "-nostdin", "-xerror",
		"-protocol_whitelist", "pipe", "-codec_whitelist", "mp3,mp3float,flac,opus,vorbis",
		"-threads", "1", "-f", format, "-i", "pipe:0", "-map", "0:a:0", "-vn", "-sn", "-dn",
		"-t", "60.1", "-ac", "1", "-ar", "16000", "-c:a", "pcm_s16le", "-f", "s16le", "pipe:1")
	cmd.Dir = dir
	cmd.Env = workerEnv()
	cmd.WaitDelay = 2 * time.Second
	cmd.Stdin = bytes.NewReader(audio)
	cmd.Stderr = io.Discard
	out := &boundedOutput{limit: maxDecodedAudio + 3200}
	cmd.Stdout = out
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		var exit *exec.ExitError
		if !errors.As(err, &exit) {
			return nil, fmt.Errorf("run FFmpeg: %w", err)
		}
		return nil, fmt.Errorf("%w: compressed audio is malformed or uses an unsupported codec", ErrInvalidRequest)
	}
	if out.Len() > maxDecodedAudio {
		return nil, fmt.Errorf("%w: audio exceeds 60 seconds", ErrInvalidRequest)
	}
	if out.Len() == 0 || out.Len()%2 != 0 {
		return nil, fmt.Errorf("%w: no complete audio samples", ErrInvalidRequest)
	}
	return out.Bytes(), nil
}
