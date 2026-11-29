# Self-Hosting Dnote Server

Please see the [doc](https://www.getdnote.com/docs/server) for more.

## Docker Installation

1. Install [Docker](https://docs.docker.com/install/).
2. Install Docker [Compose plugin](https://docs.docker.com/compose/install/linux/).
3. Create a `compose.yml` file with the following content:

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

4. Run the following to download the image and start the container

```
docker compose up -d
```

Open http://localhost:3001 in your browser and create your account. The home page shows how to connect the CLI, and the full docs are at http://localhost:3001/docs.

## Manual Installation

Download from [releases](https://github.com/dnote/dnote/releases), extract, and run:

```bash
tar -xzf dnote-server-$version-$os.tar.gz
mv ./dnote-server /usr/local/bin
dnote-server start --baseUrl=https://your.server
```

Open https://your.server in your browser and create your account. Database: `~/.local/share/dnote/server.db` (customize with `--dbPath`). Run `dnote-server start --help` for options.

Run `dnote config set apiEndpoint https://your.server/api` to connect your CLI to the server.
