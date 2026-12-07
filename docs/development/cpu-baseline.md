# CPU chat baseline

Run from the checkout on Linux with Python 3.11 or later, a built TinyDot executable, and a verified local GGUF with a chat-enabled manifest.

```sh
python3 benchmarks/chat.py bin/tinydot examples/smollm2-135m-instruct-q4_0.json /path/to/model.gguf \
  --completion-worker /path/to/llama-completion \
  --resident-worker /path/to/llama-server \
  --runs 10 --concurrency 3 --max-tokens 128 > cpu-report.json
```

The benchmark imports the artifact into a fresh store and starts a new daemon for each repetition. Cold means the first request through that daemon. Warm means a second request against the same model and daemon. The per-request adapter still starts a new worker for the warm request. The OS page cache may retain the model throughout. Concurrent warm samples send the specified number of requests together after the two serial requests.

Time to first text measures the arrival of the first content event over loopback. Completion time ends at the stream's terminal event. Both include request overhead and any queue or load time. Throughput is UTF-8 output bytes divided by end-to-end request time. Token counts, model load time, and queue wait require separate instrumentation. RSS samples sum the daemon and child processes at roughly 10 ms intervals. Shared pages can be counted twice, and brief peaks can be missed. The JSON includes binary and model fingerprints, runtime hardware, the admission estimate, individual samples, and errors. Failed requests are excluded from timing medians and make the command exit with status 1.

The manual GitHub Actions workflow `Verify Linux release candidate` uses the packaged runtime and the pinned SmolLM2 GGUF after download and verification. It builds the pinned `llama-completion` and `llama-server` workers and runs ten repetitions per mode with three concurrent clients in the warm batch. The workflow uploads `public-model-cpu-benchmark` when the benchmark produces a report, including runs with failed requests. Model files stay in the runner's temporary store. [Hosted verification workflow](../../.github/workflows/verify-linux-release.yml)

## Pinned SmolLM2 measurements

The hosted Ubuntu 24.04 verification job at `f9f371d` used SmolLM2-135M-Instruct Q4_0, the pinned 91,893,088-byte GGUF, and the packaged Linux x86-64 runtime. It verified the download and passed CLI, API, and Chromium chat checks before benchmarking. All 100 benchmark requests succeeded. [GitHub Actions run and benchmark annotations](https://github.com/Mohan99633/TinyDot/actions/runs/47906438405/job/146932260387)

| Worker | Scenario | Successful requests | Median first text | Median completion | Median output bytes/s | Median sampled peak RSS |
| --- | --- | ---: | ---: | ---: | ---: | ---: |
| Per request | Cold | 10/10 | 246.21 ms | 901.67 ms | 683.20 | 239,514 KiB |
| Per request | Warm | 10/10 | 244.28 ms | 906.53 ms | 677.10 | 240,662 KiB |
| Per request | Concurrent warm | 30/30 | 1,157.46 ms | 1,817.57 ms | 346.65 | 242,506 KiB |
| Resident | Cold | 10/10 | 319.46 ms | 1,392.90 ms | 457.34 | 242,968 KiB |
| Resident | Warm | 10/10 | 60.97 ms | 1,129.33 ms | 536.04 | 244,134 KiB |
| Resident | Concurrent warm | 30/30 | 1,183.42 ms | 2,225.15 ms | 270.36 | 246,342 KiB |

The resident worker delivered first text about four times sooner for warm serial requests. Per-request mode completed requests sooner in each scenario on this model and runner. The comparison supports keeping resident mode opt-in for now. GitHub retained the full JSON report, and Cloud blocked download from GitHub's artifact storage. The table uses the GitHub check annotations.

## Fixture measurements

Ten repetitions per mode on Cloud Linux x86-64, AMD EPYC 9V74, four runtime threads, with the pinned llama.cpp build and the 120,896-byte F32 bigram fixture. The prompt was “Explain how a compass works.” with a 128-token limit. The concurrent batch used three clients. These measurements validate the harness and characterize this fixture only.

| Worker | Scenario | Successful requests | Median first text | Median completion | Median output bytes/s | Median sampled peak RSS |
| --- | --- | ---: | ---: | ---: | ---: | ---: |
| Per request | Cold | 10/10 | 19.48 ms | 26.33 ms | 4,875 | 24,192 KiB |
| Per request | Warm | 10/10 | 18.39 ms | 25.04 ms | 5,051 | 24,456 KiB |
| Per request | Concurrent warm | 30/30 | 39.84 ms | 44.97 ms | 2,825 | 25,950 KiB |
| Resident | Cold | 10/10 | 57.00 ms | 112.80 ms | 1,126 | 28,372 KiB |
| Resident | Warm | 10/10 | 5.54 ms | 62.09 ms | 2,084 | 28,672 KiB |
| Resident | Concurrent warm | 29/30 | 88.17 ms | 128.12 ms | 991 | 29,392 KiB |

The resident worker delivered earlier first text on warm serial requests, while the per-request worker completed these fixture requests sooner. The recorded resident concurrent run had one empty response. An earlier trial also saw a resident worker connection reset. A separate exploratory run with batches of five concurrent clients completed 75/75 requests in per-request mode and 71/75 in resident mode. The four resident requests reported worker failures. Other verification ran during that trial, so its timing is excluded from the baseline. Representative-model measurements remain pending because the pinned public model is unavailable in this Cloud instance.

## Cancellation under load

```sh
python3 -B -m benchmarks.cancellation bin/tinydot --runs 20 > cancellation-report.json
```

The benchmark fills the queue with four waiting requests and confirms HTTP status 429 on overflow. In each of 20 standalone trials, it disconnects a queued client, admits a replacement on the first probe, and confirms from the worker log that the canceled prompt never ran. It then disconnects the active client and checks that the other queued requests and the replacement complete.

The active worker disappeared from Linux procfs in a median of 1.28 ms and a maximum of 1.49 ms after the benchmark initiated the disconnect, with polling at roughly 1 ms intervals. The report also records when the successful replacement probe was launched relative to the queued disconnect. That measures client-side timing. The exact instant when the server freed the queue position is unknown. These trials use a controlled subprocess and a synthetic GGUF header to exercise the scheduler and per-request worker lifecycle.

## Resident worker transport

Two runs with the pinned worker and the same CPU fixture used 20 repetitions each, with a cold request, a warm request, and a five-client warm batch per repetition. The resident adapter now opens a fresh private Unix-socket connection for each request. The same worker process keeps the loaded model across requests.

| Resident HTTP transport | Successful requests | Transport errors | Empty responses |
| --- | ---: | ---: | ---: |
| Pooled connections | 130/140 | 6 | 4 |
| Fresh connections | 134/140 | 0 | 6 |

The original transport errors were five closed idle connections and one EOF before response headers. Per-request mode completed all 140 requests in both runs. A direct request to `llama-server` also reproduced a blank completion with HTTP 200 and an `eos` terminal event.

TinyDot reports an error when a valid completion ends without usable text and keeps the resident model loaded until the regular idle timeout. A follow-up fixture run sent 75 requests in batches of five against one daemon. All 74 nonempty requests completed, one empty request returned an error, and the daemon started `llama-server` once. A fresh download attempt for the pinned SmolLM2 artifact reached the CDN redirect, where the Cloud proxy refused the connection with HTTP 403. Representative-model measurements remain pending.

## Memory admission

TinyDot selects a candidate before checking which artifact is resident. When it evicts an idle worker because the candidate differs or the estimate exceeds available RAM, it measures RAM again and reruns selection under the requested optimization profile. The reported plan and worker dispatch use the same budget. If the second measurement fails, the last measured budget still applies. Controlled regression tests cover recovery for the exact model, automatic selection of a fitting pinned variant, rejection when the budget stays too low or cannot be refreshed, and reuse of a smaller resident variant.

Two User-Mode Linux 6.1.176 boots exercised real RAM readings with the same GGUF fixture. With 320 MiB configured for the guest, the generation stream reported status 503 at 239,468,544 available bytes against a 537,253,952-byte estimate. The worker launch marker remained absent. With 800 MiB configured, a preflight estimate reported 727,879,680 available bytes and the same request completed through the CPU worker.

An 800 MiB guest also exercised eviction with the pinned resident `llama-server` worker. After a successful warm-up request, a separate guest process touched anonymous pages until `MemAvailable` fell about 3 MiB below the same 537,253,952-byte estimate. TinyDot reaped the original worker, started a replacement, and completed the native generation stream while the allocation was still held. At about 48 MiB below the estimate, TinyDot reaped the worker, returned status 503, and started no replacement. One such rejection reported 492,613,632 available bytes after eviction. Releasing the allocation allowed the next request to complete. The test verified worker launches and checked the old PIDs in guest procfs. It used a synthetic GGUF fixture and the guest's real memory accounting.

A live Linux daemon test used F32 and F16 versions of the same fixture with pinned variant manifests. Each of three configurations completed two native generation requests and one compatible chat request. The default and `auto` configurations each launched one F32 worker. `--optimize low-memory` launched one F16 worker and reused it for all three requests. The fixture checks selection and process reuse. It provides no quality or throughput measurement for representative models.
