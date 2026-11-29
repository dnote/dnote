![Dnote](assets/logo.png)
=========================

![Build Status](https://github.com/dnote/dnote/actions/workflows/ci.yml/badge.svg)

Dnote is shared memory for you and your agents. Single binary, no dependencies. Since 2017.

A **simple command line interface** for saving and finding knowledge fast. All data is stored in **one SQLite file** - portable and completely under your control. Optimized for agentic access through skills. Optional sync between devices via a self-hosted server with REST API and MCP access.

```sh
# Add a note (or omit -c to launch your editor)
dnote add linux -c "Check disk usage with df -h"

# View notes in a book
dnote view linux

# Browse notes locally in a web browser
dnote view linux --browser

# Full-text search
dnote find "disk usage"

# Sync notes
dnote sync
```

## Installation

```bash
# Linux, macOS, FreeBSD, Windows
curl -s https://www.getdnote.com/install | sh

# macOS with Homebrew
brew install dnote
```

Or [download binary](https://github.com/dnote/dnote/releases).

## AI Agents

Install the [dnote skill](https://github.com/dnote/agent-skills) to let AI agents save and look up notes. In Claude Code:

```
/plugin marketplace add dnote/agent-skills
/plugin install dnote@dnote
```

Apps without a shell, like Claude on the web and desktop, can connect to the server's MCP endpoint with an API token. See the server's docs for setup.

## Server (Optional)

Server is a binary with SQLite embedded. No database setup is required.

If using docker, create a compose.yml:

```yaml
services:
  dnote:
    image: dnote/dnote:latest
    container_name: dnote
    ports:
      - 3001:3001
    volumes:
      - ./dnote_data:/data
    restart: unless-stopped
```

Then run:

```bash
docker compose up -d
```

Open http://localhost:3001 and create your account. The server's docs are at http://localhost:3001/docs.

Or see the [guide](https://www.getdnote.com/docs/server/manual) for binary installation.

## Documentation

See the [Dnote doc](https://www.getdnote.com/docs).
