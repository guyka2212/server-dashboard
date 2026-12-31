"""Serves a folder like GitHub's releases page, to test "serverdash update".

Usage: python fake-releases.py FOLDER VERSION PORT
"""
import functools
import http.server
import sys

folder, version, port = sys.argv[1:]


class Handler(http.server.SimpleHTTPRequestHandler):
    def do_GET(self):
        if self.path == "/latest":
            self.send_response(302)
            self.send_header("Location", f"/tag/{version}")
            self.end_headers()
            return
        self.path = self.path.replace(f"/download/{version}/", "/", 1)
        super().do_GET()


http.server.ThreadingHTTPServer(("127.0.0.1", int(port)), functools.partial(Handler, directory=folder)).serve_forever()
