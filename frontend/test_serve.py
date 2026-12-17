"""Development proxy integration tests; no real credentials or services."""
import http.client
import threading
import unittest
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from serve import make_handler

class ProxyTest(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        cls.seen = []
        class Upstream(BaseHTTPRequestHandler):
            def log_message(self, *args): pass
            def do_POST(self):
                body = self.rfile.read(int(self.headers.get('Content-Length', 0)))
                cls.seen.append((self.path, self.headers, body))
                self.send_response(204 if self.path == '/logout' else 201)
                self.end_headers()
            def do_DELETE(self):
                cls.seen.append((self.path, self.headers, b''))
                self.send_response(204)
                self.end_headers()
            def do_GET(self):
                if self.path == '/shared-files':
                    cls.seen.append((self.path, self.headers, b''))
                self.send_response(401 if self.path == '/files' else 200)
                self.send_header('Content-Type', 'application/octet-stream')
                self.send_header('Content-Disposition', 'attachment; filename="check.txt"')
                self.end_headers()
                self.wfile.write(b'file contents\x00\xff')
        cls.upstream = ThreadingHTTPServer(('127.0.0.1', 0), Upstream)
        cls.frontend = ThreadingHTTPServer(('127.0.0.1', 0), make_handler(f'http://127.0.0.1:{cls.upstream.server_port}'))
        for server in (cls.upstream, cls.frontend):
            threading.Thread(target=server.serve_forever, daemon=True).start()
    @classmethod
    def tearDownClass(cls):
        for server in (cls.frontend, cls.upstream):
            server.shutdown()
            server.server_close()
    def request(self, method, path, body=None, headers=None):
        conn = http.client.HTTPConnection('127.0.0.1', self.frontend.server_port)
        conn.request(method, path, body=body, headers=headers or {})
        response = conn.getresponse()
        result = response.status, dict(response.getheaders()), response.read()
        conn.close()
        return result
    def test_static_page_and_private_helper(self):
        self.assertEqual(self.request('GET', '/')[0], 200)
        self.assertEqual(self.request('GET', '/serve.py')[0], 404)
    def test_upload_preserves_auth_and_multipart(self):
        body = b'--boundary\r\nContent-Disposition: form-data; name="file"; filename="a.txt"\r\n\r\nhello\r\n--boundary--\r\n'
        self.assertEqual(self.request('POST', '/files', body, {'Authorization': 'Bearer test-only', 'Content-Type': 'multipart/form-data; boundary=boundary'})[0], 201)
        path, headers, forwarded_body = self.seen[-1]
        self.assertEqual(path, '/files')
        self.assertEqual(headers['Authorization'], 'Bearer test-only')
        self.assertEqual(headers['Content-Type'], 'multipart/form-data; boundary=boundary')
        self.assertEqual(forwarded_body, body)
    def test_download_preserves_bytes_and_headers(self):
        status, headers, body = self.request('GET', '/files/1')
        self.assertEqual(status, 200)
        self.assertEqual(body, b'file contents\x00\xff')
        self.assertEqual(headers['Content-Disposition'], 'attachment; filename="check.txt"')
    def test_preserves_unauthorized_and_logout(self):
        self.assertEqual(self.request('GET', '/files')[0], 401)
        self.assertEqual(self.request('POST', '/logout', headers={'Authorization': 'Bearer test-only'})[0], 204)
        self.assertEqual(self.seen[-1][1]['Authorization'], 'Bearer test-only')
    def test_rejects_invalid_and_oversized_body_lengths(self):
        self.assertEqual(self.request('POST', '/files', headers={'Content-Length': '-1'})[0], 413)
        self.assertEqual(self.request('POST', '/files', headers={'Content-Length': 'invalid'})[0], 400)
        self.assertEqual(self.request('POST', '/files', headers={'Content-Length': str(12 * 1024 * 1024)})[0], 413)

    def test_unavailable_backend_reports_502(self):
        reserved = ThreadingHTTPServer(('127.0.0.1', 0), BaseHTTPRequestHandler)
        port = reserved.server_port
        reserved.server_close()
        server = ThreadingHTTPServer(('127.0.0.1', 0), make_handler(f'http://127.0.0.1:{port}'))
        threading.Thread(target=server.serve_forever, daemon=True).start()
        try:
            conn = http.client.HTTPConnection('127.0.0.1', server.server_port)
            conn.request('GET', '/health')
            response = conn.getresponse()
            self.assertEqual(response.status, 502)
            self.assertIn(b'Backend unavailable', response.read())
            conn.close()
        finally:
            server.shutdown()
            server.server_close()

    def test_sharing_routes_preserve_cookie_origin_body_and_method(self):
        headers = {
            'Cookie': 'cloudspace_session=sharing-test',
            'Origin': 'http://localhost:5173',
            'Content-Type': 'application/json',
        }
        cases = (
            ('POST', '/files/12/shares', b'{"username":"bob"}', 201),
            ('GET', '/shared-files', b'', 200),
            ('DELETE', '/files/12/shares/7', b'', 204),
        )
        for method, path, body, status in cases:
            with self.subTest(method=method, path=path):
                self.assertEqual(self.request(method, path, body or None, headers)[0], status)
                forwarded_path, forwarded_headers, forwarded_body = self.seen[-1]
                self.assertEqual(forwarded_path, path)
                self.assertEqual(forwarded_headers['Cookie'], headers['Cookie'])
                self.assertEqual(forwarded_headers['Origin'], headers['Origin'])
                self.assertEqual(forwarded_body, body)
                if body:
                    self.assertEqual(forwarded_headers['Content-Type'], headers['Content-Type'])

        for method, path in [('POST', '/files/12/unknown'), ('DELETE', '/files/12'), ('DELETE', '/files/12/shares/7/extra')]:
            self.assertEqual(self.request(method, path, headers=headers)[0], 404)
        self.assertEqual(self.request('GET', '/sharing.js')[0], 200)

    def test_invalid_upstream(self):
        for origin in ('file:///tmp', 'https://user:password@example.com', 'https://example.com/api'):
            with self.assertRaises(ValueError): make_handler(origin)

if __name__ == '__main__': unittest.main()
