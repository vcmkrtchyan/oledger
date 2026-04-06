# oledger

Web app for tracking **wallets**, **members**, and **transactions** (deposits, borrows, returns, withdrawals) with a simple admin login, SQLite storage, and Excel export.

Stack: **Go**, **Gin**, **github.com/mattn/go-sqlite3** (CGO), HTML templates under `web/`.

---

## Docker

### 1) Just run it (published image)

Use the prebuilt image `mainserver/oledger`, map a host folder to `/app/data`, and expose the app port:

```bash
docker run --rm -p 8080:8080 -v "$(pwd):/app/data" mainserver/oledger
```

Then open [http://127.0.0.1:8080](http://127.0.0.1:8080).

Use `-p HOST_PORT:8080` (for example `-p 3000:8080`) if 8080 is already taken.

### 2) Build and run locally

The image is multi-stage: build on `golang:1.25-alpine`, run on `alpine:3.21`.
The binary in the container is linked with `main.dockerBuild=true`, so SQLite is stored at `/app/data/oledger.db`.

Build:

```bash
docker build -t oledger .
```

Run:

```bash
docker run --rm -p 8080:8080 -v "$(pwd):/app/data" oledger
```

Then open [http://127.0.0.1:8080](http://127.0.0.1:8080).

Note: on Linux, first start may change ownership of the mounted folder to UID `65532` so the app can write SQLite.

---

## Run from source

Requires **Go 1.25+** (see `go.mod`) and a C toolchain (for `go-sqlite3`, e.g. `build-essential` on Ubuntu). From the repository root:

```bash
go run .
```

The server listens on **`:8080`**. SQLite is stored as **`oledger.db` in the current working directory** (same folder you run the command from). Open [http://127.0.0.1:8080](http://127.0.0.1:8080) and complete the one-time setup.

Run tests:

```bash
go test ./...
```
