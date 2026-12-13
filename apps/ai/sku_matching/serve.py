"""Independent private matcher ASGI app; no forecast/LLM configuration imports."""
import argparse
from contextlib import asynccontextmanager
from dataclasses import dataclass, field
import hmac
import json
import logging
import os
from pathlib import Path
import time
import asyncio

from fastapi import FastAPI, Security
from fastapi.exceptions import RequestValidationError
from fastapi.security import APIKeyHeader
from starlette.exceptions import HTTPException
from starlette.responses import JSONResponse

from .service_contracts import ErrorResponse, MAX_BODY_BYTES, MatchRequest, MatchResponse, VERSION, error_body, validate_response
from .service_worker import Worker, WorkerFailure

MATCH_PATH = "/internal/sku-matching/match"
ROOT = Path(__file__).resolve().parents[1]
log = logging.getLogger("sku_matching.serve")


@dataclass(frozen=True)
class Settings:
    api_key: str = field(default="", repr=False)
    model_root: str = ""
    index_root: str = ""
    text_model_root: str = ""
    deadline: float = 2.
    memory_mib: int = 768
    startup_deadline: float = 20.
    body_deadline: float = 3.

    def __post_init__(self):
        if self.api_key and (not 32 <= len(self.api_key) <= 256 or not self.api_key.isascii()):
            raise ValueError("internal key must contain 32..256 ASCII characters")
        if self.api_key.startswith("replace-with-"):
            raise ValueError("replace the example internal key before startup")
        if not .05 <= self.deadline <= 10 or not 128 <= self.memory_mib <= 1024 or not .1 <= self.startup_deadline <= 60 or not .05 <= self.body_deadline <= 10:
            raise ValueError("invalid worker/body resource limit")

    @classmethod
    def from_env(cls):
        return cls(api_key=os.environ.get("SKU_MATCHER_API_KEY", ""), model_root=os.environ.get("SKU_MATCHER_MODEL_ROOT", ""),
                   index_root=os.environ.get("SKU_MATCHER_INDEX_ROOT", ""), text_model_root=os.environ.get("SKU_MATCHER_TEXT_MODEL_ROOT", ""),
                   deadline=float(os.environ.get("SKU_MATCHER_TIMEOUT_SECONDS", "2")), memory_mib=int(os.environ.get("SKU_MATCHER_WORKER_MEMORY_MIB", "768")))


def no_duplicate_keys(items):
    result = {}
    for key, value in items:
        if key in result:
            raise ValueError("duplicate JSON field")
        result[key] = value
    return result


class RequestBoundary:
    def __init__(self, app, settings):
        self.app, self.settings = app, settings

    async def __call__(self, scope, receive, send):
        if scope["type"] != "http" or scope["path"] != MATCH_PATH:
            return await self.app(scope, receive, send)
        async def reject(status, code, retryable=False):
            await JSONResponse(error_body(code, retryable), status_code=status)(scope, receive, send)
        if scope["method"] != "POST":
            return await reject(405, "METHOD_NOT_ALLOWED")
        headers = {key.lower(): value for key, value in scope["headers"]}
        for name in (b"x-matcher-key", b"content-length", b"content-type", b"content-encoding"):
            if sum(key.lower() == name for key, value in scope["headers"]) > 1:
                return await reject(400, "DUPLICATE_REQUEST_HEADER")
        if not self.settings.api_key:
            return await reject(503, "INTERNAL_AUTH_NOT_CONFIGURED")
        if not hmac.compare_digest(headers.get(b"x-matcher-key", b""), self.settings.api_key.encode()):
            return await reject(401, "UNAUTHORIZED")
        if scope.get("query_string"):
            return await reject(400, "QUERY_PARAMETERS_NOT_ALLOWED")
        if headers.get(b"content-encoding", b"identity").lower() != b"identity" or headers.get(b"content-type", b"").split(b";")[0].strip().lower() != b"application/json":
            return await reject(415, "JSON_IDENTITY_ENCODING_REQUIRED")
        try:
            if b"content-length" in headers and (int(headers[b"content-length"]) < 0 or int(headers[b"content-length"]) > MAX_BODY_BYTES):
                return await reject(413, "PAYLOAD_TOO_LARGE")
        except ValueError:
            return await reject(400, "INVALID_CONTENT_LENGTH")
        body = bytearray()
        async def read():
            while True:
                message = await receive()
                if message["type"] == "http.disconnect":
                    raise ConnectionError("disconnected")
                body.extend(message.get("body", b""))
                if len(body) > MAX_BODY_BYTES:
                    raise OverflowError("body limit")
                if not message.get("more_body", False):
                    return
        try:
            await asyncio.wait_for(read(), timeout=self.settings.body_deadline)
            data = json.loads(bytes(body), object_pairs_hook=no_duplicate_keys, parse_constant=lambda value: (_ for _ in ()).throw(ValueError("nonfinite JSON")))
            if isinstance(data, dict) and "schema_version" in data and data["schema_version"] != VERSION:
                return await reject(422, "UNSUPPORTED_SCHEMA_VERSION")
        except OverflowError:
            return await reject(413, "PAYLOAD_TOO_LARGE")
        except asyncio.TimeoutError:
            return await reject(408, "REQUEST_BODY_TIMEOUT", True)
        except ConnectionError:
            return
        except (ValueError, RecursionError):
            return await reject(422, "INVALID_JSON")
        sent = False
        async def replay():
            nonlocal sent
            if not sent:
                sent = True
                return {"type": "http.request", "body": bytes(body), "more_body": False}
            return await receive()
        await self.app(scope, replay, send)


def create_app(settings=None, worker_factory=Worker):
    settings = settings or Settings.from_env()
    config = {"model_root": settings.model_root, "index_root": settings.index_root, "text_model_root": settings.text_model_root}
    worker = worker_factory(config, deadline=settings.deadline, memory_mib=settings.memory_mib, startup_deadline=settings.startup_deadline)
    @asynccontextmanager
    async def lifespan(app):
        if settings.api_key:
            await worker.start()
        try:
            yield
        finally:
            await worker.close()
    app = FastAPI(title="OctoFlow internal SKU matcher", version=VERSION, lifespan=lifespan, docs_url=None, redoc_url=None, openapi_url=None)
    app.state.worker = worker
    app.add_middleware(RequestBoundary, settings=settings)

    @app.exception_handler(RequestValidationError)
    async def invalid_request(request, exception):
        return JSONResponse(error_body("INVALID_REQUEST"), status_code=422)

    @app.exception_handler(HTTPException)
    async def http_error(request, exception):
        return JSONResponse(error_body("NOT_FOUND" if exception.status_code == 404 else "HTTP_ERROR"), status_code=exception.status_code)

    @app.get("/health")
    async def health():
        result = dict(worker.health)
        if not settings.api_key or worker.process is None or not worker.process.is_alive():
            result.update(status="unavailable", ml_ready=False, reason_code="INTERNAL_AUTH_NOT_CONFIGURED" if not settings.api_key else "WORKER_UNAVAILABLE")
        return {"service": "sku-matching", "schema_version": VERSION, **result, "worker_peak_rss_mib": worker.peak_rss_mib,
                "limits": {"body_bytes": MAX_BODY_BYTES, "batch_sources": 16, "snapshots": 256, "candidate_pairs": 2048, "inference_seconds": settings.deadline, "worker_memory_mib": settings.memory_mib}}

    @app.get("/ready")
    async def ready():
        result = await health()
        return JSONResponse(result, status_code=200 if result["status"] in {"ready", "degraded"} else 503)

    @app.post(MATCH_PATH, response_model=MatchResponse,
              responses={code: {"model": ErrorResponse} for code in (400, 401, 408, 413, 415, 422, 503, 504)})
    async def match(request: MatchRequest, _internal_key: str | None = Security(APIKeyHeader(name="X-Matcher-Key", scheme_name="MatcherInternalKey", auto_error=False))):
        started = time.monotonic()
        try:
            data = await worker.submit(request.model_dump())
            result = validate_response(data, request)
            log.info("match status=%s sources=%d candidates=%d elapsed_ms=%.3f", result.status, len(request.candidate_scopes),
                     sum(len(row.candidate_ids) for row in request.candidate_scopes), (time.monotonic()-started)*1000)
            return result
        except WorkerFailure as error:
            log.warning("match failure=%s sources=%d elapsed_ms=%.3f", error.code, len(request.candidate_scopes), (time.monotonic()-started)*1000)
            return JSONResponse(error_body(error.code, True), status_code=error.status)
        except Exception:
            log.warning("match failure=INVALID_WORKER_RESPONSE sources=%d", len(request.candidate_scopes))
            return JSONResponse(error_body("INVALID_WORKER_RESPONSE", True), status_code=503)
    return app


app = create_app()


def main(argv=None):
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--port", type=int, default=8092)
    parser.add_argument("--export-openapi", type=Path)
    args = parser.parse_args(argv)
    if args.export_openapi:
        args.export_openapi.parent.mkdir(parents=True, exist_ok=True)
        args.export_openapi.write_text(json.dumps(app.openapi(), sort_keys=True, indent=2)+"\n", encoding="utf-8")
        return
    import uvicorn
    uvicorn.run("sku_matching.serve:app", host="127.0.0.1", port=args.port, workers=1, access_log=False, limit_concurrency=32, timeout_keep_alive=5, h11_max_incomplete_event_size=16384)


if __name__ == "__main__":
    main()
