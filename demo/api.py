import os
from http.server import BaseHTTPRequestHandler, HTTPServer

status = int(os.environ["ORDER_STATUS"])
orders = errors = 0


class API(BaseHTTPRequestHandler):
    def do_GET(self):
        global orders, errors
        code, body = 200, "ok"
        if self.path == "/orders":
            orders += 1
            errors += status >= 500
            code, body = status, str(status)
        elif self.path == "/metrics":
            body = f"orders_total {orders}\norder_errors_total {errors}\n"
        elif self.path != "/health":
            code, body = 404, "missing"
        self.send_response(code)
        self.send_header("Content-Type", "text/plain; version=0.0.4")
        self.end_headers()
        self.wfile.write(body.encode())


HTTPServer(("0.0.0.0", 8000), API).serve_forever()
