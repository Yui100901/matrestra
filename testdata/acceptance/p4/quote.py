#!/usr/local/bin/python3
"""Local pricing service and its independent deployment health probe."""
import json
import os
import socket
import sys
from http.client import HTTPConnection
from http.server import BaseHTTPRequestHandler, HTTPServer
from pathlib import Path

CURRENT = Path("/srv/releases/quote/current")
ADDRESS = ("127.0.0.1", 8181)


class Pricing(BaseHTTPRequestHandler):
    def do_GET(self):
        if self.path not in ("/health", "/quote?units=3"):
            self.send_error(404)
            return
        rates = json.loads(CURRENT.read_text())
        # Simulate a host-specific incompatibility, after switching the file.
        failed = socket.gethostname() == "prod1" and rates["version"] == "B"
        result = {"pid": os.getpid(), "version": rates["version"]}
        if self.path.startswith("/quote") and not failed:
            result["total"] = rates["price"] * 3
        body = json.dumps(result).encode()
        self.send_response(503 if failed else 200)
        self.send_header("Content-Type", "application/json")
        self.send_header("Content-Length", str(len(body)))
        self.end_headers()
        self.wfile.write(body)


def probe(path):
    if path != CURRENT:
        return False
    conn = HTTPConnection(*ADDRESS, timeout=3)
    try:
        conn.request("GET", "/health")
        reply = conn.getresponse()
        return reply.status == 200 and json.load(reply)["version"] == json.loads(path.read_text())["version"]
    finally:
        conn.close()


if __name__ == "__main__":
    if sys.argv[1] == "serve":
        HTTPServer(ADDRESS, Pricing).serve_forever()
    else:
        sys.exit(0 if probe(Path(sys.argv[1])) else 1)
