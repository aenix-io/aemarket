# syntax=docker/dockerfile:1
# The browser worker of aemarket's Content section: Chromium on an Xvfb
# display, x11vnc and noVNC for the browser view, and aemarket-browser,
# which runs the jobs. Build from the repository root:
#   docker build -f deploy/content-browser/Dockerfile -t ghcr.io/aenix-io/aemarket-browser:dev .

FROM --platform=$BUILDPLATFORM golang:1.27-bookworm AS build
ARG TARGETOS
ARG TARGETARCH
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY cmd/ cmd/
COPY internal/ internal/
COPY pkg/ pkg/
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build -trimpath -ldflags="-s -w" -o /out/aemarket-browser ./cmd/aemarket-browser

FROM debian:bookworm-slim
RUN apt-get update \
 && DEBIAN_FRONTEND=noninteractive apt-get install -y --no-install-recommends \
      chromium xvfb x11vnc novnc websockify tini ca-certificates \
      fonts-dejavu-core fonts-liberation fonts-noto-color-emoji fonts-noto-cjk \
 && rm -rf /var/lib/apt/lists/* \
 && ln -s /usr/share/novnc/vnc.html /usr/share/novnc/index.html \
 && useradd --uid 10001 --create-home --shell /usr/sbin/nologin browser \
 && mkdir -p /profiles && chown browser:browser /profiles
COPY --from=build /out/aemarket-browser /usr/local/bin/aemarket-browser
COPY deploy/content-browser/entrypoint.sh /usr/local/bin/entrypoint.sh
ENV DISPLAY=:99 \
    AEMARKET_BROWSER_PROFILES=/profiles \
    AEMARKET_BROWSER_CHROME=/usr/bin/chromium \
    SCREEN=1440x1000x24
USER 10001
EXPOSE 6080
ENTRYPOINT ["/usr/bin/tini", "--", "/usr/local/bin/entrypoint.sh"]
