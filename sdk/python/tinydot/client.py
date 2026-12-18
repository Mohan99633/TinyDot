import base64
from collections.abc import Sequence
import http.client
import ipaddress
import json
from typing import Any, Literal, NotRequired, TypedDict
from urllib.parse import quote, urlencode, urlsplit


class ChatMessage(TypedDict):
    role: Literal["system", "user", "assistant"]
    content: str


class PipelineDefinition(TypedDict):
    schemaVersion: Literal[1]
    id: str
    task: Literal["retrieval"]
    embeddingModel: str
    rerankingModel: str
    candidateCount: int
    topN: int
    answerModel: NotRequired[str]


class Passage(TypedDict):
    index: int
    embeddingScore: float
    relevanceScore: float


class RetrievalAnswer(TypedDict):
    model: str
    status: Literal["cited", "insufficient_context", "unverified"]
    text: NotRequired[str]
    citations: NotRequired[list[int]]


class RetrievalResult(TypedDict):
    embeddingModel: str
    rerankingModel: str
    results: list[Passage]
    answer: NotRequired[RetrievalAnswer]


class ScannedPage(TypedDict):
    image: bytes
    media_type: Literal["image/png", "image/jpeg"]


class ScannedRetrievalResult(RetrievalResult):
    documents: list[str]


class SpokenRetrievalResult(RetrievalResult):
    query: str


class TinyDotError(Exception):
    """An HTTP error returned by TinyDot."""

    def __init__(self, status: int, message: str):
        self.status = status
        self.message = message
        super().__init__(f"TinyDot HTTP {status}: {message}")


class TinyDotClient:
    """Synchronous client for buffered requests to a TinyDot server origin."""

    def __init__(
        self,
        base_url: str = "http://127.0.0.1:8080",
        *,
        password: str | None = None,
        timeout: float = 150,
    ):
        origin = urlsplit(base_url)
        host = origin.hostname
        if (
            origin.scheme not in ("http", "https")
            or not host
            or origin.username is not None
            or origin.path not in ("", "/")
            or origin.query
            or origin.fragment
        ):
            raise ValueError("base_url must be a TinyDot HTTP or HTTPS origin")
        if password is not None and origin.scheme == "http" and not _loopback(host):
            raise ValueError("sending a TinyDot password to a remote host requires HTTPS")
        self._connect = (
            http.client.HTTPSConnection if origin.scheme == "https" else http.client.HTTPConnection
        )
        self._host = host
        self._port = origin.port
        self._password = password
        self._timeout = timeout

    def health(self) -> dict[str, Any]:
        return self._request("GET", "/api/v1/health")

    def hardware(self) -> dict[str, Any]:
        return self._request("GET", "/api/v1/hardware")

    def models(self) -> list[dict[str, Any]]:
        return self._request("GET", "/api/v1/models")

    def generate(self, model: str, prompt: str, *, max_tokens: int | None = None) -> str:
        response = self._post("/api/v1/generate", model=model, prompt=prompt, maxTokens=max_tokens)
        return response["text"]

    def chat(
        self, model: str, messages: Sequence[ChatMessage], *, max_tokens: int | None = None
    ) -> dict[str, Any]:
        return self._post(
            "/v1/chat/completions", model=model, messages=list(messages), max_tokens=max_tokens,
        )

    def embeddings(
        self,
        model: str,
        inputs: str | Sequence[str],
        *,
        encoding_format: Literal["float", "base64"] = "float",
    ) -> dict[str, Any]:
        return self._post(
            "/v1/embeddings", model=model, input=inputs if isinstance(inputs, str) else list(inputs),
            encoding_format=encoding_format,
        )

    def rerank(
        self, model: str, query: str, documents: Sequence[str], *, top_n: int | None = None
    ) -> dict[str, Any]:
        return self._post("/v1/rerank", model=model, query=query, documents=list(documents), top_n=top_n)

    def vision(self, model: str, prompt: str, image: bytes, *, max_tokens: int | None = None) -> str:
        response = self._post(
            "/api/v1/vision", model=model, prompt=prompt,
            image=base64.b64encode(image).decode("ascii"), maxTokens=max_tokens,
        )
        return response["text"]

    def ocr(self, image: bytes, *, content_type: Literal["image/png", "image/jpeg"] = "image/png") -> str:
        response = self._request("POST", "/api/v1/ocr", image, content_type=content_type)
        return response["text"]

    def speech(
        self,
        text: str,
        *,
        model: str | None = None,
        voice: str | None = None,
        format: Literal["wav", "mp3", "flac"] = "wav",
    ) -> bytes:
        return self._post("/api/v1/audio/speech", raw=True, text=text, model=model, voice=voice, format=format)

    def transcribe(
        self,
        audio: bytes,
        *,
        model: str | None = None,
        content_type: Literal["audio/wav", "audio/mpeg", "audio/flac", "audio/ogg"] = "audio/wav",
    ) -> str:
        path = "/api/v1/audio/transcriptions"
        if model is not None:
            path += "?" + urlencode({"model": model})
        response = self._request("POST", path, audio, content_type=content_type)
        return response["text"]

    def retrieve(
        self,
        embedding_model: str,
        reranking_model: str,
        query: str,
        documents: Sequence[str],
        *,
        candidate_count: int | None = None,
        top_n: int | None = None,
    ) -> RetrievalResult:
        return self._post(
            "/api/v1/pipelines/retrieval", embeddingModel=embedding_model, rerankingModel=reranking_model,
            query=query, documents=list(documents), candidateCount=candidate_count, topN=top_n,
        )

    def list_pipelines(self) -> list[PipelineDefinition]:
        return self._request("GET", "/api/v1/pipelines")

    def save_pipeline(self, definition: PipelineDefinition) -> PipelineDefinition:
        return self._post_json("/api/v1/pipelines", definition)

    def update_pipeline(self, expected: PipelineDefinition, definition: PipelineDefinition) -> PipelineDefinition:
        """Replace a saved pipeline only if the supplied snapshot is still current."""
        body = json.dumps({"expected": expected, "definition": definition}).encode("utf-8")
        return self._request("PUT", _pipeline_path(expected["id"]), body, content_type="application/json")

    def get_pipeline(self, pipeline_id: str) -> PipelineDefinition:
        return self._request("GET", _pipeline_path(pipeline_id))

    def run_pipeline(self, pipeline_id: str, query: str, documents: Sequence[str]) -> RetrievalResult:
        return self._post(_pipeline_path(pipeline_id) + "/run", query=query, documents=list(documents))

    def scan_pipeline(self, pipeline_id: str, query: str, pages: Sequence[ScannedPage]) -> ScannedRetrievalResult:
        """Search uploaded images. Result and citation indices follow the page order."""
        return self._post(_pipeline_path(pipeline_id) + "/scan", query=query, pages=[
            {"image": base64.b64encode(page["image"]).decode("ascii"), "mediaType": page["media_type"]}
            for page in pages
        ])

    def voice_pipeline(
        self, pipeline_id: str, audio: bytes, documents: Sequence[str], *,
        transcription_model: Literal["pocketsphinx", "whisper-tiny-en"] | None = None,
    ) -> SpokenRetrievalResult:
        """Search documents using an audio recording. The result includes the transcribed query."""
        return self._post(
            _pipeline_path(pipeline_id) + "/voice", audio=base64.b64encode(audio).decode("ascii"),
            documents=list(documents), transcriptionModel=transcription_model,
        )

    def delete_pipeline(self, pipeline_id: str) -> None:
        self._request("DELETE", _pipeline_path(pipeline_id))

    def _post(self, path: str, *, raw: bool = False, **fields: Any) -> Any:
        return self._post_json(path, {key: value for key, value in fields.items() if value is not None}, raw=raw)

    def _post_json(self, path: str, payload: object, *, raw: bool = False) -> Any:
        body = json.dumps(payload, ensure_ascii=False).encode("utf-8")
        return self._request("POST", path, body, content_type="application/json", raw=raw)

    def _request(
        self,
        method: str,
        path: str,
        body: bytes | None = None,
        *,
        content_type: str | None = None,
        raw: bool = False,
    ) -> Any:
        headers: dict[str, str | bytes] = {}
        if content_type is not None:
            headers["Content-Type"] = content_type
        if self._password is not None:
            if path.startswith("/v1/"):
                headers["Authorization"] = b"Bearer " + self._password.encode("utf-8")
            else:
                credentials = base64.b64encode(f"tinydot:{self._password}".encode("utf-8"))
                headers["Authorization"] = b"Basic " + credentials
        connection = self._connect(self._host, self._port, timeout=self._timeout)
        try:
            connection.request(method, path, body, headers)
            with connection.getresponse() as response:
                data = response.read()
                if not 200 <= response.status < 300:
                    raise TinyDotError(response.status, _error_message(data) or response.reason)
                if response.status == 204:
                    return None
                return data if raw else json.loads(data)
        finally:
            connection.close()


def _pipeline_path(pipeline_id: str) -> str:
    if not pipeline_id or pipeline_id in (".", ".."):
        raise ValueError("expected a saved pipeline ID")
    return f"/api/v1/pipelines/{quote(pipeline_id, safe='')}"


def _loopback(host: str) -> bool:
    if host == "localhost":
        return True
    try:
        return ipaddress.ip_address(host).is_loopback
    except ValueError:
        return False


def _error_message(data: bytes) -> str | None:
    try:
        payload = json.loads(data)
    except ValueError:
        return None
    error = payload.get("error") if isinstance(payload, dict) else None
    if isinstance(error, dict):
        error = error.get("message")
    return error if isinstance(error, str) else None
