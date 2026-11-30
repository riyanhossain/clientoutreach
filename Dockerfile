# One bot instance (architecture-fleet §3): a static binary on a minimal base
# with CA certificates and time-zone data, running as a non-root user.

FROM golang:1.27.4-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY cmd ./cmd
COPY internal ./internal
ARG VERSION=dev
RUN CGO_ENABLED=0 go build -trimpath -ldflags "-s -w -X main.version=${VERSION}" -o /out/outreach ./cmd/outreach \
 && mkdir /out/data /out/publishing

FROM gcr.io/distroless/static-debian13:nonroot
COPY --from=build /out/outreach /usr/local/bin/outreach
# A new volume mounted at /data or /publishing takes this directory's owner and mode.
COPY --from=build --chown=65532:65532 --chmod=700 /out/data /data
COPY --from=build --chown=65532:65532 --chmod=700 /out/publishing /publishing
USER 65532:65532
WORKDIR /data
ENV OUTREACH_CONTAINER=1 OUTREACH_ADDR=0.0.0.0:7878
EXPOSE 7878
HEALTHCHECK CMD ["outreach", "healthcheck"]
ENTRYPOINT ["outreach"]
CMD ["serve"]
