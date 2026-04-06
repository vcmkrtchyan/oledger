# oledger

Web app for tracking **wallets**, **members**, and **transactions** (deposits, borrows, returns, withdrawals) with a simple admin login, SQLite storage, and Excel export.

Stack: **Go**, **Gin**, **modernc.org/sqlite** (pure Go, no CGO), HTML templates under `web/`.

---

## Run from source

Requires **Go 1.25+** (see `go.mod`). From the repository root:

```bash
go run .
```

The server listens on **`:8080`**. SQLite is stored as **`oledger.db` in the current working directory** (same folder you run the command from). Open [http://127.0.0.1:8080](http://127.0.0.1:8080) and complete the one-time setup.

Run tests:

```bash
go test ./...
```

---

## Run with Docker

The image is **multi-stage**: build on `golang:1.25-alpine`, run on **`alpine:3.21`**. The binary is linked with **`main.dockerBuild=true`**, which tells the app to use a fixed DB path inside the container: **`/app/data/oledger.db`**. The HTTP port inside the container is always **8080**; map it to any host port you like.

The entrypoint creates `/app/data`, fixes ownership for the non-root user, then starts the server.

### Build

```bash
docker build -t oledger .
```

### Run (persist data in your current directory)

Mount the host directory you are in onto `/app/data`. The database file **`oledger.db`** will appear in that directory.

```bash
docker run --rm -p 8080:8080 -v "$(pwd):/app/data" oledger
```

Then open [http://127.0.0.1:8080](http://127.0.0.1:8080).

**Port mapping:** use `-p HOST_PORT:8080` (for example `-p 3000:8080`) if 8080 is already taken on your machine.

**Note:** On Linux, the first start may change ownership of the mounted folder to the container user (UID **65532**) so the process can write SQLite. If you prefer not to mount your whole current directory, use a dedicated folder instead, for example:

```bash
mkdir -p ./oledger-data
docker run --rm -p 8080:8080 -v "$(pwd)/oledger-data:/app/data" oledger
```

### Advanced: image build flag

The Dockerfile defines **`ARG DOCKER_BUILD=true`** (default). The Go build uses `-X main.dockerBuild=${DOCKER_BUILD}`. To produce a container image whose binary behaves like a local build (DB file `oledger.db` in the working directory **inside** the container, not under `/app/data`), you could use:

```bash
docker build --build-arg DOCKER_BUILD=false -t oledger:local-mode .
```

That is rarely needed; the default is intended for normal container use with a volume on `/app/data`.
