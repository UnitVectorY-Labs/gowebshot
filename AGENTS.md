# gowebshot Agent Notes

This is a Go command-line application and interactive TUI for capturing webpage screenshots via headless Chrome/Chromium using the Chrome DevTools Protocol (CDP), following idiomatic Go conventions.

## Repo Conventions For The Agent
- Treat `docs/` as required source of truth alongside code. When behavior changes, update the matching doc pages in the same PR.
- Keep dependencies minimal and prefer stdlib. Add third-party packages only when they materially improve correctness or output quality.
