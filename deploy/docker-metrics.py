#!/usr/bin/python3
"""Read only selected stats from Docker. Never relay client headers, body or query."""
import http.client
import http.server
import json
import re
import socket
import socketserver


class Docker(http.client.HTTPConnection):
    def connect(self):
        self.sock = socket.socket(socket.AF_UNIX)
        self.sock.settimeout(4)
        self.sock.connect("/run/docker.sock")


def metrics(path):
    path = re.sub(r"^/v\d+\.\d+/", "/", path.split("?", 1)[0])
    if path in ("/_ping", "/version", "/containers/json"):
        return path
    if re.fullmatch(r"/containers/[0-9a-f]{12,64}/stats", path):
        return path + "?stream=false&one-shot=true"
    return None


class Handler(http.server.BaseHTTPRequestHandler):
    def log_message(self, fmt, *args):
        pass

    def do_GET(self):
        path = metrics(self.path)
        if path is None:
            self.send_error(403)
            return
        conn = Docker("localhost")
        try:
            conn.request("GET", path)
            reply = conn.getresponse()
            if reply.status != 200:
                self.send_error(reply.status)
                return
            body = reply.read()
            if path == "/containers/json":
                fields = {"Id", "Names", "Image", "ImageID", "Created", "State", "Status"}
                body = json.dumps([{k: v for k, v in row.items() if k in fields}
                                   for row in json.loads(body)]).encode()
            self.send_response(200)
            self.send_header("Content-Type", "text/plain" if path == "/_ping" else "application/json")
            self.send_header("Content-Length", str(len(body)))
            if path == "/_ping" and reply.getheader("Api-Version"):
                self.send_header("Api-Version", reply.getheader("Api-Version"))
            self.end_headers()
            if self.command == "GET":
                self.wfile.write(body)
        except (ValueError, OSError, http.client.HTTPException):
            self.send_error(503)
        finally:
            conn.close()

    do_HEAD = do_GET


class Server(socketserver.ThreadingUnixStreamServer):
    daemon_threads = True
    request_queue_size = 32

    def get_request(self):
        conn, _ = super().get_request()
        conn.settimeout(5)
        return conn, ("localhost", 0)


if __name__ == "__main__":
    with Server("", Handler, bind_and_activate=False) as server:
        server.socket.close()
        server.socket = socket.socket(fileno=3)
        server.serve_forever()
