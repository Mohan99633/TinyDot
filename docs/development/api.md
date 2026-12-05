# Native HTTP API

The UI and these endpoints share the runtime origin. The native API is versioned under `/api/v1`. JSON errors use `{"error":"message"}`.

| Method and path | Purpose |
| --- | --- |
| `GET /api/v1/health` | Runtime readiness, version, and whether the worker executable was found |
| `GET /api/v1/hardware` | OS, CPU, and available memory and storage information where reported |
| `GET /api/v1/models` | Local model manifests |
| `GET /api/v1/registry/search?q=…` | Up to 16 public Hugging Face metadata results. Sends the search term to Hugging Face. |
| `POST /api/v1/audio/speech` | Offline speech synthesis. Accepts `{"text":"…","voice":"en-us","format":"wav"}` and returns audio bytes. |
| `POST /api/v1/audio/transcriptions` | Offline English transcription. Accepts a raw audio body and returns `{"text":"…"}`. |
| `POST /api/v1/generate` | Local text completion with one installed model. Returns `{"text":"…" }`. |

```sh
curl --json '{"model":"example:local","prompt":"Once upon a time","maxTokens":64}' \
  http://localhost:8080/api/v1/generate
```

Generation accepts an 8 KiB UTF-8 prompt and 1–512 new tokens. It is bounded to two minutes, returns 429 when the process-local worker is busy, and cancels on client disconnect. Responses are buffered. Remote access requires the configured credentials and exact Host, and browser requests must stay same-origin. See the compatibility surface below for OpenAI client usage.

Speech defaults to the configured `espeak-ng` worker with voice `en-us` or `en-gb`. Set `model: "piper-amy"` and voice `amy` to use the configured neural worker. Each model uses its default voice when the native request omits `voice`. The optional `format` field accepts `wav` (default), `mp3`, or `flac`. MP3 and FLAC require a configured FFmpeg encoder. The response media types are `audio/wav`, `audio/mpeg`, and `audio/flac` respectively. The endpoint accepts up to 4096 UTF-8 bytes and cancels on client disconnect. It returns 503 when the worker is unavailable and 429 when the speech worker is busy.

```sh
curl --json '{"text":"TinyDot speaks locally.","voice":"en-us"}' \
  http://localhost:8080/api/v1/audio/speech --output speech.wav
```

Transcription accepts mono or stereo 16-bit PCM WAV at 8–48 kHz. With FFmpeg explicitly configured, it also accepts MP3 (`audio/mpeg`), FLAC (`audio/flac`), and Ogg Vorbis or Opus (`audio/ogg`). Audio is limited to 12 MiB per file. PocketSphinx and Whisper tiny.en accept up to 60 decoded seconds. Whisper divides recordings longer than 30 seconds at quiet points when possible, then returns one transcript in recording order. The native endpoint defaults to PocketSphinx. To select Whisper, use `?model=whisper-tiny-en` on the transcription path. Empty recognition returns an empty string. Invalid audio returns 400, oversized bodies 413, and an unavailable worker or required decoder 503. The API cancels the worker on disconnect and caps a transcription at 60 seconds.

```sh
curl -H 'Content-Type: audio/wav' --data-binary @recording.wav \
  http://localhost:8080/api/v1/audio/transcriptions
```

## OpenAI-compatible audio

Use `http://127.0.0.1:8080/v1` as the client base URL. A loopback server requires no credential. SDKs that insist on an API key can pass a placeholder such as `local-only`; the SDK sends requests to the configured TinyDot URL. For an explicitly authorized remote bind, pass the configured `TINYDOT_PASSWORD` as the Bearer token over HTTPS. Native routes still use their existing remote authentication.

| Path | Supported request and response |
| --- | --- |
| `POST /v1/audio/speech` | JSON body with `input` and an explicit model and voice. Use `espeak-ng` with `en-us` or `en-gb`, or `piper-amy` with `amy`. Returns WAV by default. Set `response_format` to `wav`, `mp3`, or `flac`. Compressed output requires a configured FFmpeg encoder. Supports normal speed only. |
| `POST /v1/audio/transcriptions` | Multipart `file` and model `pocketsphinx` or `whisper-tiny-en`. English (`language: "en"`), with JSON or plain-text output and optional zero temperature. Input formats and limits match the native endpoint. |

This compatibility surface covers the two audio operations above. Alternative model IDs, formats outside those listed above, timestamps, and SSE are outside the supported subset. Errors on these routes follow the OpenAI error envelope.

```python
from pathlib import Path
from openai import OpenAI

client = OpenAI(base_url="http://127.0.0.1:8080/v1", api_key="local-only")
audio = client.audio.speech.create(
    model="espeak-ng", voice="en-us", input="All AI. All Local.", response_format="wav"
)
Path("speech.wav").write_bytes(audio.content)

transcript = client.audio.transcriptions.create(
    model="pocketsphinx", file=Path("recording.wav"), response_format="json"
)
print(transcript.text)
```
