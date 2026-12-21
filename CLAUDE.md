# Project instructions

Before any RAGFlow / ZS-RAG work, read and follow [AGENTS.md](AGENTS.md), the authoritative project guide and persistent record of user requirements. For frontend work, also read [web/AGENTS.md](web/AGENTS.md).

The highest-priority repository requirements are:

- Develop using `docker-compose-dev.yml` with source mounts and hot reload for the frontend (`zs-rag-web/` on port 9223, service `frontend-new`) and Go backend. Do not start the legacy 9222 frontend (`web/`). Start with `docker compose -f docker-compose-dev.yml up --build -d`; preparation is documented in `docker/dev/README.md`.
- All frontend development happens exclusively in `zs-rag-web/` (port 9223) using the Paperclip style, existing light/dark theme tokens (`--surface`, `--border`, `--nav-active-text`, `--creation-primary`), and shared component styles. See `zs-rag-web/AGENTS.md` and `web/AGENTS.md`.

Apply these requirements to every subsequent development task. Consult `AGENTS.md` for the complete rules and validation commands.
