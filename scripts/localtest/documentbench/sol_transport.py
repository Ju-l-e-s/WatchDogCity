"""Single-attempt HTTP transport for the authorized bench runner."""
import hashlib
import http.client
import json
import os
import re
import ssl
import time
import urllib.error
import urllib.request
import uuid


class NoRedirect(urllib.request.HTTPRedirectHandler):
    def redirect_request(self, *args, **kwargs):
        return None


class TransportError(Exception):
    pass


def _write(path, value):
    with os.fdopen(os.open(path, os.O_WRONLY | os.O_CREAT | os.O_EXCL, 0o600), "w") as out:
        json.dump(value, out)
        out.flush()
        os.fsync(out.fileno())


def _failure(error):
    if isinstance(error, urllib.error.URLError):
        error = error.reason
    if isinstance(error, http.client.RemoteDisconnected):
        return "remote_disconnected"
    if isinstance(error, (http.client.IncompleteRead, EOFError)):
        return "body_truncated"
    if isinstance(error, TimeoutError):
        return "socket_timeout"
    if isinstance(error, ssl.SSLError):
        return "tls_error"
    if isinstance(error, ConnectionResetError):
        return "connection_reset"
    if isinstance(error, http.client.HTTPException):
        return "http_protocol"
    return "io_error"


def post(url, data, key, timeout, work, label):
    """Reserve an attempt on disk, capture sanitized diagnostics, return complete bytes."""
    client_id = uuid.uuid4().hex
    req = urllib.request.Request(url, data=data, headers={
        "Authorization": "Bearer " + key, "Content-Type": "application/json",
        "X-Client-Request-Id": client_id,
    })
    opener = urllib.request.build_opener(urllib.request.ProxyHandler({}), NoRedirect)
    _write(work / (label + ".pending"), {
        "sha256": hashlib.sha256(data).hexdigest(), "time": time.time(),
        "client_request_id": client_id,
    })
    meta = {"stage": "headers"}
    start = time.monotonic()

    def headers(response):
        meta.update(status=response.code, headers_seconds=round(time.monotonic() - start, 3))
        protocol = getattr(response, "version", None)
        if protocol in (10, 11):
            meta["http_version"] = {10: "1.0", 11: "1.1"}[protocol]
        request_id = response.headers.get("x-request-id", "")
        if re.fullmatch(r"req_[a-fA-F0-9]{8,64}", request_id):
            meta["request_id"] = request_id

    try:
        with opener.open(req, timeout=timeout) as response:
            headers(response)
            meta["stage"] = "body"
            expected = response.length
            raw = response.read(2 << 20)
            meta["bytes"] = len(raw)
            if len(raw) >= 2 << 20:
                raise TransportError("body_too_large")
            if expected is not None and len(raw) != expected:
                raise TransportError("body_truncated")
        meta["stage"] = "complete"
        return raw
    except urllib.error.HTTPError as error:
        with error:
            headers(error)
        meta["failure"] = "http_status"
        raise TransportError("HTTP " + str(error.code)) from None
    except TransportError as error:
        meta["failure"] = str(error)
        raise
    except (OSError, EOFError, http.client.HTTPException, ValueError) as error:
        meta["failure"] = _failure(error)
        reason = error.reason if isinstance(error, urllib.error.URLError) else error
        if isinstance(reason, OSError) and type(reason.errno) is int:
            meta["errno"] = reason.errno
        raise TransportError(meta["stage"] + " " + meta["failure"]) from None
    finally:
        meta["seconds"] = round(time.monotonic() - start, 3)
        _write(work / (label + ".transport.json"), meta)
