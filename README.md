# tinyserve

Tiny single-EXE static file server for Windows. HTTP + HTTPS with auto-generated self-signed cert. ~2 MB UPX-packed.

Built for the case "double-click an EXE → browser opens → HTML/JS/WebM is served from the current folder".

## Features

- Single static binary, no runtime, no installer.
- HTTP and HTTPS run side by side. On first start, a local CA (`ca.pem` / `ca-key.pem`) and a leaf cert (`cert.pem` / `key.pem`) are generated next to the EXE. Leaf cert covers `localhost`, `127.0.0.1` and `::1`. ECDSA P-256, 10-year CA, 2-year leaf.
- Two-cert design (CA + leaf) is required because modern Chrome rejects self-signed-as-CA certs as "not secure" even when trusted. Same pattern mkcert uses.
- HTTP range requests via `http.ServeContent` — WebM / MP4 streaming and seeking work out of the box.
- Optional one-time install of the cert into the Windows CurrentUser trust store, so Chrome and Edge stop showing "Not secure".
- Optional directory listing mode that ignores `index.html`.
- Auto-opens the default browser on start.

## Usage

```
tinyserve.exe                                auto-create ./webroot, serve on :8080 + :8443, open browser
tinyserve.exe -w C:\videos                   serve an existing folder (short form)
tinyserve.exe --webroot=C:\videos            same, long form
tinyserve.exe --http=0 --https=443           HTTPS only on the default port
tinyserve.exe -l                             show directory listing, ignore index.html
tinyserve.exe -i                             force re-install of CA in trust store
tinyserve.exe -o=false                       don't open the browser
```

POSIX-style flags: `-x` for short, `--name` for long. Short flags can be combined (`-il` = `-i -l`).

Cert files (`ca.pem`, `ca-key.pem`, `cert.pem`, `key.pem`) are stored next to the EXE, **not** inside the webroot — so they are never accessible over HTTP.

All flags:

| Long              | Short | Default            | Meaning                                                          |
|-------------------|-------|--------------------|------------------------------------------------------------------|
| `--webroot`       | `-w`  | `<exedir>/webroot` | Folder to serve. Auto-created on first start with a sample `index.html` if no other folder is given. |
| `--dir`           | `-d`  | `""`               | Alias for `--webroot`.                                           |
| `--http`          |       | `8080`             | HTTP port. `0` disables HTTP.                                    |
| `--https`         |       | `8443`             | HTTPS port. `0` disables HTTPS.                                  |
| `--open`          | `-o`  | `true`             | Open the default browser on start.                               |
| `--list`          | `-l`  | `false`            | Force directory listing even when `index.html` exists.           |
| `--installcert`   | `-i`  | `false`            | Force re-install of CA in Windows trust store.                   |
| `--no-installcert`|       | `false`            | Skip auto-install of CA on first run.                            |
| `--certdir`       |       | `""`               | Override location of cert files. Default: next to EXE.           |

## HTTPS trust

Self-signed certs are by definition not trusted by browsers. Three ways to deal with that:

1. **Auto-install on first run** (default): the CA is installed into the Windows CurrentUser Root store automatically when `ca.pem` is freshly generated. Windows shows a one-time confirmation dialog. Chrome and Edge trust it immediately afterwards. No admin rights needed. Pass `-no-installcert` to opt out.
2. **Force re-install**: `tinyserve.exe -installcert` (e.g. after manually deleting it from the trust store).
3. **Manual `certutil`**: `certutil -user -addstore Root ca.pem`.
4. **Click through the warning** every time. Browser remembers it per origin.

Firefox uses its own trust store. Import `ca.pem` manually under `about:preferences#privacy` → Certificates → Import.

### Removing the CA later

```
certutil -user -delstore Root "tinyserve local CA"
```

## Build from source

Requires Go 1.21+.

```
go build -ldflags="-s -w" -o tinyserve.exe .
upx --best --lzma tinyserve.exe        # optional, ~6.6 MB → ~2 MB
```

## Sizes

| Build                                | Size   |
|--------------------------------------|--------|
| `go build`                           | 9.4 MB |
| `go build -ldflags="-s -w"`          | 6.6 MB |
| + `upx --best --lzma`                | 2.0 MB |

## License

MIT.
