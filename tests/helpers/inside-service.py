#!/usr/bin/env python3
"""A stand-in for an inside service, for tests.

Speaks TLS, demands a client certificate from the installation's CA, and
answers with exactly what it received: the path, the headers, and the name on
the certificate that was presented. That is what lets a test say what the
inside was told about a caller, rather than guessing.

    inside-service.py CERT KEY CA ADDR PORT
"""
import http.server
import json
import ssl
import sys

cert, key, ca, addr, port = sys.argv[1:6]


class Handler(http.server.BaseHTTPRequestHandler):
    protocol_version = "HTTP/1.1"

    def _answer(self):
        peer = self.connection.getpeercert() or {}
        cn = ""
        for rdn in peer.get("subject", ()):
            for k, v in rdn:
                if k == "commonName":
                    cn = v
        body = json.dumps({
            "path": self.path,
            "method": self.command,
            "client_cn": cn,
            "headers": {k: v for k, v in self.headers.items()},
        }, indent=1).encode()
        self.send_response(200)
        self.send_header("Content-Type", "application/json")
        self.send_header("Content-Length", str(len(body)))
        self.end_headers()
        self.wfile.write(body)

    do_GET = do_POST = _answer

    def log_message(self, *args):
        pass


ctx = ssl.SSLContext(ssl.PROTOCOL_TLS_SERVER)
ctx.load_cert_chain(cert, key)
ctx.load_verify_locations(ca)
ctx.verify_mode = ssl.CERT_REQUIRED          # no certificate, no conversation
srv = http.server.ThreadingHTTPServer((addr, int(port)), Handler)
srv.socket = ctx.wrap_socket(srv.socket, server_side=True)
srv.serve_forever()
