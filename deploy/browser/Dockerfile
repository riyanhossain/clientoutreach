# Browser environment image (architecture-fleet §16.2):
# Ordinary Chromium on a virtual display (Xtigervnc), noVNC served by
# websockify on 6080 (gated by OUTREACH_VIEW_KEY), and Chromium's DevTools
# endpoint on 9222. Non-root, hardened for read-only root and dropped caps.

FROM debian:trixie-slim

RUN apt-get update \
 && DEBIAN_FRONTEND=noninteractive apt-get install -y --no-install-recommends \
      ca-certificates \
      chromium \
      fonts-liberation \
      novnc \
      socat \
      tigervnc-standalone-server \
      tzdata \
      websockify \
 && rm -rf /var/lib/apt/lists/*

# Non-root user matching the product image's UID/GID convention (65532).
RUN groupadd -g 65532 outreach \
 && useradd -u 65532 -g 65532 -M -d /tmp/home -s /usr/sbin/nologin outreach \
 && mkdir -p /data /opt/outreach \
 && chown 65532:65532 /data \
 && chmod 700 /data

COPY --chmod=644 view_auth.py /opt/outreach/view_auth.py
COPY --chmod=755 start.sh /opt/outreach/start.sh

USER 65532:65532
WORKDIR /data

EXPOSE 9222 6080

ENTRYPOINT ["/opt/outreach/start.sh"]
