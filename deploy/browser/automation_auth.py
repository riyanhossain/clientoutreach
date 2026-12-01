"""Relay Chromium's automation endpoint only to holders of OUTREACH_VIEW_KEY.

Usage: automation_auth.py PORT UPSTREAM_PORT ADDRESS...

Listens on PORT at each ADDRESS. A connection is relayed to
127.0.0.1:UPSTREAM_PORT only when its first request head carries exactly one
X-Outreach-View-Key equal to OUTREACH_VIEW_KEY. The relay removes that header
and passes every other byte unchanged both ways, so Chromium's own Host and
Origin checks still apply. Anything else gets 403 and is closed, and nothing
reaches Chromium.
"""

import asyncio
import hmac
import os
import sys

HEADER_NAME = b"x-outreach-view-key"
HEAD_TIMEOUT_SECONDS = 10
FORBIDDEN = b"HTTP/1.1 403 Forbidden\r\nContent-Length: 0\r\nConnection: close\r\n\r\n"


def without_key(head, key):
    """Return head without its key header, or None unless it has exactly one, equal to key."""
    request_line, *headers = head.split(b"\r\n")[:-2]
    kept, keys = [], []
    for header in headers:
        name, _, value = header.partition(b":")
        if name.lower() == HEADER_NAME:
            keys.append(value.strip(b" \t"))
        else:
            kept.append(header)
    if len(keys) != 1 or not hmac.compare_digest(keys[0], key):
        return None
    return b"\r\n".join([request_line, *kept, b"", b""])


async def pipe(reader, writer):
    """Copy reader to writer until either side ends, then close writer.

    Closing one side ends the other direction's read too, so both pipes stop.
    """
    try:
        while data := await reader.read(65536):
            writer.write(data)
            await writer.drain()
    except OSError:
        pass
    finally:
        writer.close()


async def relay(reader, writer, key, upstream_port):
    try:
        head = await asyncio.wait_for(reader.readuntil(b"\r\n\r\n"), HEAD_TIMEOUT_SECONDS)
        head = without_key(head, key)
    except (asyncio.IncompleteReadError, asyncio.LimitOverrunError, asyncio.TimeoutError, OSError):
        head = None
    if head is None:
        writer.write(FORBIDDEN)
        writer.close()
        return
    try:
        upstream_reader, upstream_writer = await asyncio.open_connection("127.0.0.1", upstream_port)
    except OSError:
        writer.close()
        return
    upstream_writer.write(head)
    await asyncio.gather(pipe(reader, upstream_writer), pipe(upstream_reader, writer))


async def serve(key, port, upstream_port, addresses):
    server = await asyncio.start_server(lambda r, w: relay(r, w, key, upstream_port), addresses, port)
    # The tests read the port from this line, so it ends with the port.
    print("browser: automation relay listening on port", server.sockets[0].getsockname()[1], flush=True)
    await server.serve_forever()


def main():
    key = os.environ.get("OUTREACH_VIEW_KEY", "").encode()
    if not key:
        sys.exit("browser: OUTREACH_VIEW_KEY is required")
    port, upstream_port, *addresses = sys.argv[1:]
    asyncio.run(serve(key, int(port), int(upstream_port), addresses))


if __name__ == "__main__":
    main()
