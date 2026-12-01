"""websockify authentication plugin requiring the OUTREACH_VIEW_KEY header."""

import hmac
import os

from websockify.auth_plugins import AuthenticationError, BasePlugin

HEADER_NAME = "X-Outreach-View-Key"


class HeaderAuth(BasePlugin):
    """Allow HTTP and WebSocket requests only when X-Outreach-View-Key matches."""

    def __init__(self, src=None):
        super().__init__(src)
        key = os.environ.get("OUTREACH_VIEW_KEY", "")
        if not key:
            raise RuntimeError("OUTREACH_VIEW_KEY must be set and non-empty")
        self._key = key

    def authenticate(self, headers, target_host, target_port):
        values = headers.get_all(HEADER_NAME)
        if not values or len(values) != 1 or not hmac.compare_digest(values[0], self._key):
            raise AuthenticationError(
                response_code=403,
                response_msg="Forbidden",
                log_msg="missing or invalid view key",
            )
