"""Check package HTTP diagnostics without exposing request or response data."""
from io import BytesIO
import json
import unittest
from unittest.mock import patch

from smoke import request


class RequestTests(unittest.TestCase):
    def reply(self, status, data, header=None):
        response = BytesIO(data)
        response.status = status
        response.getheader = {"X-Request-ID": header, "Set-Cookie": "session=test; HttpOnly"}.get
        return response

    def test_unexpected_status(self):
        rid = "A" * 26
        problem = json.dumps(dict(code="permission_denied", requestId=rid, detail="private")).encode()
        for reply, expected, diagnostic in (
            (self.reply(403, problem, rid), 200, f" requestId={rid} code=permission_denied"),
            (self.reply(403, problem), 200, f" requestId={rid} code=permission_denied"),
            (self.reply(403, problem, "B" * 26), 200, " requestId=conflict code=permission_denied"),
            (self.reply(403, b'{"code":"unknown_code","requestId":"private"}'), 200, ""),
            (self.reply(403, b'{"code":[]}', "private"), 200, ""),
            (self.reply(403, b"not JSON", rid), 200, f" requestId={rid}"),
            (self.reply(403, problem + b" " * 2048), 200, ""),
            (self.reply(200, problem, rid), 403, f" requestId={rid}"),
        ):
            with self.subTest(status=reply.status), patch("smoke.http.client.HTTPConnection") as connect:
                conn = connect.return_value
                conn.getresponse.return_value = reply
                with self.assertRaises(RuntimeError) as failure:
                    request(1, "/private?secret=value", {"proof": "private"}, "session=private", expected)
                self.assertEqual(str(failure.exception), f"HTTP expected {expected}, got {reply.status}{diagnostic}")
                self.assertLessEqual(reply.tell(), 1025 if reply.status >= 400 else 0)
                conn.request.assert_called_once()
                conn.close.assert_called_once()

    @patch("smoke.http.client.HTTPConnection")
    def test_expected_error_preserves_response(self, connect):
        connect.return_value.getresponse.return_value = self.reply(403, b'{"code":"permission_denied"}')
        self.assertEqual(request(1, "/", status=403), ({"code": "permission_denied"}, "session=test"))
