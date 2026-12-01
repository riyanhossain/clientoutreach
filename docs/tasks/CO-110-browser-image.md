---
id: CO-110
title: The browser environment image
milestone: R6
wave: 36
priority: P0
size: M
area: browser
difficulty: D3
profile: agy-neon-high
reviewers: []
depends_on: [CO-109]
owns: [deploy/browser/**]
---

## Context
R6 runs each environment, one browser holding the owner's signed-in accounts, in its own container (PRD-v2 §11.3 and §12). The fleet drives it over the Chrome DevTools Protocol and passes its screen to the owner for sign-in. No bot ever reaches it. PRD-v2 §15 requires every piece of adopted open-source software to be confirmed (licence, upkeep, memory, interface) before a task depends on it, so this task builds the image and records those facts. The architecture proposes the ordinary browser on a virtual display rather than Chromium's headless mode; the owner confirms that (architecture-fleet §16.2). Names and rules: architecture-fleet §16.1 and §16.2.

## Change
1. **Check current official sources** (Debian's package pages, each project's licence and documentation, Chromium's command-line and DevTools documentation, noVNC and websockify) and record in `deploy/browser/README.md`, each fact with its source and the date you read it:
   - the licence of every component, and whether any feature needed here is paid;
   - that each component is packaged for amd64 and arm64;
   - memory at idle and with one heavy public page open;
   - how Chromium exposes its automation endpoint to another container: address binding, the Host and Origin checks, `--remote-allow-origins` and `--user-data-dir`;
   - how the view can require a key in a request header that the fleet adds (websockify's authentication options, or an equivalent).
2. **`deploy/browser/Dockerfile` and its start script:** Chromium on a virtual display, a VNC server, and noVNC served by websockify on `6080`; the automation endpoint on `9222`; the profile in `/data/profile`; a non-root user. The view refuses any request without the key in `OUTREACH_VIEW_KEY`, and the container refuses to start without it.
3. **Harden it as far as Chromium allows:** a read-only root with tmpfs, all capabilities dropped, `no-new-privileges`, and shared memory sized or not used. **Chromium's own sandbox:** if it can't run on Docker's default security profile without extra privileges, `ask` the coordinator with your evidence before using `--no-sandbox`.
4. **Propose a memory limit** from your measurement, for CO-115's Compose entry, in the README.

## Interfaces
- **Consumes:** no code. The contract in architecture-fleet §16.2: ports `9222` and `6080`, the volume at `/data`, `OUTREACH_VIEW_KEY`.
- **Produces:** the image built from `deploy/browser/`; its start contract (ports, profile path, `OUTREACH_VIEW_KEY`, and the header that carries the view key); the fact record `deploy/browser/README.md`.

## Constraints
- Free and open source only: no paid image, service or licence. Prefer Debian packages to third-party images. If a maintained open-source image does the same job with fewer parts, name it in the PR and `ask` before switching.
- Never sign in to any account, and never load a logged-in page. Measure memory with local test pages and one public page, signed out.
- No fingerprint spoofing of any kind: no changed user agent, and no flag that hides automation (PRD-v2 §3).
- Nothing may depend on macOS or on one Docker runtime.
- No Go code.
- Never contact a real person or a live account; tests use in-process fakes.

## Ownership
May edit the paths in `owns`. Ask the coordinator before touching anything else.

## Acceptance
- [ ] The image builds for amd64 and arm64 (`docker buildx build --platform linux/amd64,linux/arm64`, or one native build of each); output in the PR.
- [ ] Evidence, using an ad hoc network and `docker run`: from a second container on the same network, the automation endpoint answers `/json/version`, and the view answers only with the key.
- [ ] Evidence that a page loaded in the browser can open neither the automation endpoint's websocket nor the view: a local test page that tries both, and the refusal each one gets.
- [ ] `deploy/browser/README.md` cites a source and a date for every licence, platform and memory fact, and gives the proposed memory limit.
- [ ] `make verify` is green.

## References
PRD-v2 §3, §11.3, §12, §15 and §17 · architecture-fleet §16.1 and §16.2
