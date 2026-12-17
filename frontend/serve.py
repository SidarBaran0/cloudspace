#!/usr/bin/env python3
"""Serve the frontend and proxy its API requests to an existing backend."""
import argparse
import http.client
import os
import re
from pathlib import Path
from http.server import SimpleHTTPRequestHandler, ThreadingHTTPServer
from urllib.parse import urlsplit

ROOT = Path(__file__).resolve().parent
API_PATHS = {'/login', '/login/keycloak', '/logout', '/session', '/files', '/shared-files', '/health', '/account/keycloak/challenge', '/account/keycloak/link'}

MAX_BODY = 11 * 1024 * 1024


def make_handler(upstream):
    target = urlsplit(upstream)
    if target.scheme not in ('http', 'https') or not target.hostname or target.username or target.password or target.query or target.fragment or target.path not in ('', '/'):
        raise ValueError('API_UPSTREAM must be an HTTP(S) origin without credentials, path, query or fragment')

    class Handler(SimpleHTTPRequestHandler):
        def __init__(self, *args, **kwargs):
            super().__init__(*args, directory=str(ROOT), **kwargs)

        def log_message(self, format, *args):
            # Do not log request URLs, headers, passwords, or tokens.
            pass

        def end_headers(self):
            self.send_header('Cache-Control', 'no-store')
            self.send_header('X-Content-Type-Options', 'nosniff')
            super().end_headers()

        def do_GET(self):
            if urlsplit(self.path).path in API_PATHS or urlsplit(self.path).path.startswith('/files/'):
                self.proxy()
            elif urlsplit(self.path).path in ('/', '/index.html', '/style.css', '/app.js', '/sharing.js', '/config.js', '/keycloak.js', '/node_modules/keycloak-js/lib/keycloak.js', '/node_modules/keycloak-js/lib/deprecations.js'):
                super().do_GET()
            else:
                self.send_error(404)

        def do_HEAD(self):
            if urlsplit(self.path).path in ('/', '/index.html', '/style.css', '/app.js', '/sharing.js', '/config.js', '/keycloak.js', '/node_modules/keycloak-js/lib/keycloak.js', '/node_modules/keycloak-js/lib/deprecations.js'):
                super().do_HEAD()
            else:
                self.send_error(404)

        def do_POST(self):
            if urlsplit(self.path).path in ('/login', '/login/keycloak', '/logout', '/files', '/account/keycloak/challenge', '/account/keycloak/link') or re.fullmatch(r'/files/[1-9][0-9]*/shares', urlsplit(self.path).path):
                self.proxy()
            else:
                self.send_error(404)

        def do_DELETE(self):
            if re.fullmatch(r'/files/[1-9][0-9]*/shares/[1-9][0-9]*', urlsplit(self.path).path):
                self.proxy()
            else:
                self.send_error(404)

        def proxy(self):
            if self.headers.get('Transfer-Encoding'):
                self.send_error(400, 'Transfer encoding is unsupported')
                return
            try:
                length = int(self.headers.get('Content-Length', '0'))
            except ValueError:
                self.send_error(400)
                return
            if length < 0 or length > MAX_BODY:
                self.send_error(413)
                return
            body = self.rfile.read(length) if length else None
            headers = {key: self.headers[key] for key in ('Authorization', 'Content-Type', 'Accept', 'Cookie', 'Origin', 'X-Keycloak-ID-Token') if self.headers.get(key)}
            connection_type = http.client.HTTPSConnection if target.scheme == 'https' else http.client.HTTPConnection
            connection = connection_type(target.hostname, target.port, timeout=100)
            try:
                connection.request(self.command, self.path, body=body, headers=headers)
                response = connection.getresponse()
                # Buffer before sending headers so an upstream failure has a coherent response.
                data = response.read()
                self.send_response(response.status)
                for key in ('Content-Type', 'Content-Disposition'):
                    if response.getheader(key):
                        self.send_header(key, response.getheader(key))
                # Preserve every Set-Cookie header, including multiple cookies.
                for key, value in response.getheaders():
                    if key.lower() == 'set-cookie':
                        self.send_header(key, value)
                self.send_header('Content-Length', str(len(data)))
                self.end_headers()
                self.wfile.write(data)
            except (OSError, http.client.HTTPException):
                self.send_error(502, 'Backend unavailable. Check API_UPSTREAM or your Kubernetes port-forward.')
            finally:
                connection.close()

    return Handler


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('--port', type=int, default=5173)
    parser.add_argument('--bind', default='127.0.0.1')
    args = parser.parse_args()
    upstream = os.environ.get('API_UPSTREAM', 'http://127.0.0.1:8080')
    handler = make_handler(upstream)
    server = ThreadingHTTPServer((args.bind, args.port), handler)
    print(f'Frontend: http://{args.bind}:{args.port}', flush=True)
    print('API proxy configured; backend connectivity has NOT been verified.', flush=True)
    print('Use Check backend connection on the login page. Ctrl+C to stop.', flush=True)
    try:
        server.serve_forever()
    except KeyboardInterrupt:
        pass
    finally:
        server.server_close()


if __name__ == '__main__':
    main()
