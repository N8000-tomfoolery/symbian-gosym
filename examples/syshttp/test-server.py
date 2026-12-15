# Test server for examples/syshttp (gosym README "System HTTP"): 127.0.0.1:8766, which qembian's WLAN shows the
# phone as 10.0.3.2:8766. Run: nix shell nixpkgs#python3 -c python3 -I test-server.py
import http.server, json
class H(http.server.BaseHTTPRequestHandler):
    protocol_version = "HTTP/1.1"
    def send(self, code, body, ctype="text/plain", extra=()):
        self.send_response(code)
        self.send_header("Content-Type", ctype)
        self.send_header("Content-Length", str(len(body)))
        for k, v in extra:
            self.send_header(k, v)
        self.end_headers()
        if self.command != "HEAD":
            self.wfile.write(body)
    def do_GET(self):
        print("GET", self.path, dict(self.headers), flush=True)
        if self.path == "/hello":
            self.send(200, b"hello from the PC\n", extra=[("X-Test", "a"), ("Set-Cookie", "k=v; Path=/")])
        elif self.path == "/redir":
            self.send(302, b"", extra=[("Location", "/hello")])
        elif self.path == "/big":
            self.send(200, bytes(i % 251 for i in range(300000)), "application/octet-stream")
        elif self.path == "/slow":
            import time; time.sleep(5); self.send(200, b"slow\n")
        elif self.path == "/headers":
            self.send(200, json.dumps(dict(self.headers)).encode(), "application/json")
        else:
            self.send(404, b"not found\n")
    do_HEAD = do_GET
    def do_POST(self):
        n = int(self.headers.get("Content-Length", "0"))
        b = self.rfile.read(n)
        print("POST", self.path, dict(self.headers), len(b), flush=True)
        self.send(200, json.dumps({"len": len(b), "ctype": self.headers.get("Content-Type"), "body": b.decode(errors="replace")}).encode(), "application/json")
http.server.ThreadingHTTPServer(("127.0.0.1", 8766), H).serve_forever()
