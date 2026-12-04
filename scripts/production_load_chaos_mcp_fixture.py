"""The deterministic MCP server the load-chaos gate mounts as Aura's memory sidecar."""

from __future__ import annotations

import contextlib
import http.server
import json
import threading


class MCPFixtureHandler(http.server.BaseHTTPRequestHandler):
    protocol_version = "HTTP/1.1"

    def do_DELETE(self) -> None:
        self.send_response(200)
        self.send_header("Content-Length", "0")
        self.end_headers()

    def do_POST(self) -> None:
        length = int(self.headers.get("Content-Length", "0"))
        request = json.loads(self.rfile.read(length) or b"{}")
        method = request.get("method")
        if method == "notifications/initialized":
            self.send_response(202)
            self.send_header("Content-Length", "0")
            self.end_headers()
            return
        if method == "initialize":
            result = {
                "protocolVersion": "2025-06-18",
                "capabilities": {"tools": {}},
                "serverInfo": {"name": "aura-chaos-fixture", "version": "1"},
            }
        elif method == "tools/list":
            result = {
                "tools": [
                    {
                        "name": "memory_search",
                        "description": "Deterministic readiness fixture.",
                        "inputSchema": {"type": "object"},
                        "annotations": {
                            "readOnlyHint": True,
                            "destructiveHint": False,
                        },
                    }
                ]
            }
        elif method == "tools/call":
            payload = {"facts": []}
            result = {
                "content": [
                    {
                        "type": "text",
                        "text": json.dumps(
                            payload,
                            separators=(",", ":"),
                        ),
                    }
                ],
                "structuredContent": payload,
            }
        elif method == "ping":
            result = {}
        else:
            self.send_error(400, "unexpected MCP method")
            return
        body = json.dumps(
            {"jsonrpc": "2.0", "id": request.get("id"), "result": result}
        ).encode()
        self.send_response(200)
        self.send_header("Content-Type", "application/json")
        self.send_header("Mcp-Session-Id", "aura-chaos-session")
        self.send_header("Content-Length", str(len(body)))
        self.end_headers()
        with contextlib.suppress(BrokenPipeError, ConnectionResetError):
            self.wfile.write(body)

    def log_message(self, _format: str, *_args: object) -> None:
        return


class MCPFixture:
    def __init__(self) -> None:
        self.server: http.server.ThreadingHTTPServer | None = None
        self.thread: threading.Thread | None = None

    def __enter__(self) -> MCPFixture:
        self.server = http.server.ThreadingHTTPServer(
            ("0.0.0.0", 0), MCPFixtureHandler
        )
        self.server.daemon_threads = True
        self.thread = threading.Thread(
            target=self.server.serve_forever, daemon=True
        )
        self.thread.start()
        return self

    def __exit__(self, *_args: object) -> None:
        if self.server:
            self.server.shutdown()
            self.server.server_close()
        if self.thread:
            self.thread.join(timeout=3)

    @property
    def port(self) -> int:
        if not self.server:
            raise RuntimeError("MCP fixture is not running")
        return int(self.server.server_address[1])

    @property
    def url(self) -> str:
        return f"http://127.0.0.1:{self.port}/mcp/"
