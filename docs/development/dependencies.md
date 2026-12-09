# Dependency and distribution notes

| Direct dependency | Purpose | Upstream license |
| --- | --- | --- |
| [go-sqlite3](https://github.com/mattn/go-sqlite3) | CGO SQLite driver, including the SQLite amalgamation | MIT driver; SQLite public domain |
| [gofrs/flock](https://github.com/gofrs/flock) | Cross-platform file locking | BSD-3-Clause |
| [React](https://github.com/facebook/react) | Embedded UI | MIT |
| [Lucide](https://github.com/lucide-icons/lucide) | UI icons | ISC; see package license for Feather-derived icons |
| [Vite](https://github.com/vitejs/vite) | Frontend build tooling | MIT |
| [TypeScript](https://github.com/microsoft/TypeScript) | Frontend type checking | Apache-2.0 |
| [llama.cpp](https://github.com/ggml-org/llama.cpp) | Optional separate CPU inference workers | MIT. TinyDot includes the upstream license beside its encoder stdout patch in `patches/`. |

| [eSpeak NG](https://github.com/espeak-ng/espeak-ng) | Optional external CPU speech synthesis worker | GPL-3.0-or-later. The executable and its voice data are installed separately. |

| [PocketSphinx](https://github.com/cmusphinx/pocketsphinx) | Optional Python CPU speech recognition worker and bundled English acoustic assets | BSD-style upstream license. Review package notices before redistribution. |
| [Tesseract](https://github.com/tesseract-ocr/tesseract) | Optional offline OCR worker with separately installed English language data | Apache-2.0. TinyDot packages ship the interface. Configure the worker and language data separately. |

| [FFmpeg](https://ffmpeg.org/) | Optional external audio decoder and encoder | LGPL or GPL, depending on build configuration. TinyDot does not distribute the executable. |

| [sherpa-onnx](https://github.com/k2-fsa/sherpa-onnx) | Optional CPU worker for Piper synthesis and Whisper transcription | Apache-2.0 project. Review engine dependencies, model card, and dataset terms if packaging. |

Review the Go and npm lockfile graphs before a release and ship applicable third-party notices. Build and CI dependencies do not need to be preinstalled by runtime users. Models carry their own license terms. No model weights are distributed in this repository.
