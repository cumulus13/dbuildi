# dbuildi

🌐 **English** · [Bahasa Indonesia](README.id.md)

A log parser for `docker build` / `docker buildx build` with a **live progress bar**, **per-severity
colors**, **Growl (GNTP) notifications**, and a **non-zero exit code** when the build really fails.

It is a Go port of the original `dbuildi.py` (Python + rich + gntplib): a single static binary, **standard
library only**, with much smarter log classification.

```bash
docker build . 2>&1 | dbuildi
docker buildx build --progress=plain . 2>&1 | dbuildi --log build.log -s
```

> Always add `2>&1`: Docker writes BuildKit progress to **stderr**.

## Why it is smarter than the Python version

The Python script used substring matching: any line containing `error`, `debug`, `warn`, `step`, … was
assigned that level. Package names, modules and CLI flags were therefore colored as errors/debug/warnings:

| Line                                       | Python (old) | Go (new) |
|--------------------------------------------|--------------|----------|
| `Unpacking libwarning-perl ...`            | warning      | info     |
| `Setting up python3-debug ...`             | debug        | info     |
| `Collecting error-handler==1.0`            | error        | info     |
| `ENV DEBUG=1`, `--log-level=debug`         | debug        | info     |
| `Found 0 errors`                           | error        | info     |
| `exit code: 0`                             | error        | info     |
| `npm ERR! code E404`                       | error        | error    |
| `src/a.c:12:5: warning: unused variable`   | warning      | warning  |
| `ModuleNotFoundError: No module named 'x'` | info         | error    |

How it works:

1. **BuildKit prefix splitting.** `#5 0.345 text` is split into *step hash* + *timestamp* + *payload*.
   Only the payload is classified; `#5` and `0.345` are never treated as content.
2. **Identifier-aware word boundaries.** A level keyword counts only when it is *not glued* to identifier
   characters (`A-Za-z0-9_ - . / \`). `liberror-perl`, `python3-debug`, `error_handler` and
   `golang.org/x/errors` never match.
3. **Level position.** Delimited keywords (`ERROR:`, `[warn]`, `(DEBUG)`) only count near the start of the
   line (≤ 48 chars). Standalone UPPERCASE words (`DEBUG`, `FAILED`) must be surrounded by whitespace or
   brackets, so `DEBUG=1` does not match.
4. **Tool-specific patterns:** `npm ERR!/WARN`, apt `E:/W:/Err:`, gcc/clang `file:line:col: error`, Go
   compile errors, Rust `error[E0xxx]`, Python `Traceback` / `XxxError:` / `XxxWarning:`, `curl: (N)`,
   `command not found`, `No such file or directory`, `Permission denied`, …
5. **Structured logs:** `level=debug`, `{"level":"warn"}`, `severity=error`.
6. **Summary exceptions:** `0 errors`, `no warnings`, `errors: 0` → info.
7. **Package-manager noise** (`Get:`, `Unpacking`, `Setting up`, `Collecting`, `Downloading`, …) is forced
   to info so package names can never trigger a color.
8. **A failed build is a Docker message, not arbitrary text.** `failed to solve`, `did not complete
   successfully`, `returned a non-zero code: N` are *fatal* only when they come from Docker itself (lines
   without a RUN-output timestamp). A program inside `RUN` that prints "failed to solve" does not fail the
   build.
9. **Exit code** depends on those fatal failures, not on how many lines contain the word "error" (many
   successful builds print it). Use `--strict` for the old behavior.
10. **Error context blocks.** Output of the failing step and the `------ > [2/3] RUN ...:` block plus the
    Dockerfile excerpt are tinted (`errctx`) so they read as one group, without inflating the error count.
11. **Multi-stage progress.** `[builder 1/4]` + `[stage-1 1/3]` count as 7 total steps (the old version
    jumped between 4 and 3). Each line's prefix uses the step owned by its hash (`[builder 2/4]`), not the
    last global step.

## Features kept from the original

* Reads stdin; supports classic (`Step 1/5 :`), BuildKit plain (`#4 [2/5] RUN`) and BuildKit pretty
  (`=> [2/8]`, `=> CACHED`, `=> ERROR`) formats.
* ANSI is stripped before matching; `\r` segments (Docker TTY progress) are processed separately.
* Live progress bar (spinner, description, bar, elapsed time) that disappears when done (transient).
* Same colors as the rich version (table below).
* Magenta `[YYYY/MM/DD HH:MM:SS.mmm]` timestamp, cyan step label.
* Growl/GNTP: app `Docker STDIN`, events `error failed warning warn debug success cached step progress info`,
  title `[LEVEL] Docker STDIN`, `dbuildi.png` icon, sticky option.
* `--log FILE`, `--debug`, `--no-growl`, `-s/--sticky`.
* Exit code `1` on failure, `0` on success, `130` on Ctrl+C.

### Colors

| Level      | Style                         |
|------------|-------------------------------|
| error      | white on red, blinking        |
| failed     | red on yellow                 |
| warning    | black on `#FFFF00`            |
| debug      | black on `#FFAA00`            |
| success    | black on `#AAFF00`            |
| cached     | black on `#55AA00`            |
| step       | white on blue                 |
| progress   | bold blue                     |
| info       | `#00FFFF`                     |
| errctx     | `#FF5555` (new)               |

Needs a truecolor (24-bit) terminal. Colors are disabled automatically when stdout is not a TTY or
`NO_COLOR` is set.

## Intentional behavior changes

* A step header is printed once per step (`step` style). The Python version only updated the bar, so
  `ERROR [..]` lines were never visible.
* Growl: identical messages within 2 seconds are dropped; sending is asynchronous and never blocks the
  stream. The default `--notify` matches the Python version (`warning,error,failed,debug,success,progress`);
  change it if `debug` is too noisy.
* Non-fatal error-level lines no longer fail the build (unless `--strict`).

## Install

### From a release (recommended)

Download the archive for your platform from the
[Releases](../../releases) page (linux / macOS / windows, amd64 + arm64), verify it with `SHA256SUMS`,
and put `dbuildi` on your `PATH`:

```bash
sha256sum -c --ignore-missing SHA256SUMS
tar -xzf dbuildi_vX.Y.Z_linux_amd64.tar.gz
sudo install dbuildi_vX.Y.Z_linux_amd64/dbuildi /usr/local/bin/
```

### From source

Requires Go ≥ 1.21.

```bash
make build      # produces ./dbuildi
make test       # go vet + unit tests
make install    # go install
make dist       # cross-compile + archives + SHA256SUMS into dist/
make demo       # run against testdata/*.log
```

Put `dbuildi.png` next to the binary (or use `--icon`) if you want an icon on notifications.

## Options

| Option                | Description                                                           |
|-----------------------|-----------------------------------------------------------------------|
| `-s`, `--sticky`      | Sticky notifications                                                  |
| `--no-growl`          | Disable Growl/GNTP                                                    |
| `--growl-host HOST`   | Growl host (default `127.0.0.1`)                                      |
| `--growl-port PORT`   | GNTP port (default `23053`)                                           |
| `--icon FILE`         | PNG icon                                                              |
| `--notify LIST`       | Levels sent to Growl, comma-separated                                 |
| `--log FILE`          | Append raw log lines to FILE                                          |
| `--debug`             | Print every raw line (`%q`)                                           |
| `--strict`            | Fail the build on any error-level line                                |
| `--no-color`          | Disable colors                                                        |
| `--no-progress`       | Disable the progress bar                                              |
| `--version`           | Print the version                                                     |

## CI/CD (GitHub Actions)

Workflows live in `.github/workflows/`:

| File          | Trigger                         | What it does                                                                                   |
|---------------|---------------------------------|------------------------------------------------------------------------------------------------|
| `ci.yml`      | push to main/master, PRs, manual | `gofmt` + `go vet`; tests on Ubuntu, Windows, macOS (`macos-latest` + `macos-15`) and Go `oldstable`; smoke-tests the binary against `testdata/`; cross-compiles 6 targets and uploads them as artifacts |
| `release.yml` | tag `v*`, manual (dry run)       | tests, builds archives via `scripts/dist.sh`, publishes a GitHub Release with auto-generated notes and `SHA256SUMS` |
| `dependabot.yml` | weekly / monthly              | keeps action versions and Go modules up to date                                                |

Notes:

* **No `macos-13` / `macos-14`.** `macos-13` is retired and `macos-14` retires on 2 Nov 2026. CI uses
  `macos-latest` (currently `macos-26`, arm64) and `macos-15`. Intel macOS binaries are cross-compiled on
  Linux (`GOOS=darwin GOARCH=amd64`) rather than built on an Intel runner, so no retired image is needed.
* Actions in use: `actions/checkout@v7`, `actions/setup-go@v7`, `actions/upload-artifact@v7`. Releases use
  the preinstalled `gh` CLI instead of a third-party action. Dependabot will open PRs for newer majors;
  for stricter supply-chain hygiene you can pin each action to a commit SHA.
* The job token has read-only permissions by default; only the release job gets `contents: write`.

### Cutting a release

```bash
git tag v1.0.0
git push origin v1.0.0
```

Tags containing a hyphen (e.g. `v1.1.0-rc1`) are published as pre-releases. Run `release.yml` manually
(*Actions → Release → Run workflow*) for a dry run that only uploads the build output as an artifact.

## Project layout

```
main.go             CLI, stdin loop, build state, exit code
classify.go         smart classification + BuildKit prefix parser
steps.go            step regexes, multi-stage progress tracker, ANSI strip
ui.go               colors, live progress bar
growl.go            minimal GNTP/1.0 client (REGISTER/NOTIFY, binary icon)
classify_test.go    table tests: classification, steps, tracker
testdata/           sample successful and failed logs
scripts/dist.sh     cross-compile + archives + checksums
.github/            CI, release, dependabot
```

## Limitations

* Classification is heuristic; output from tools with unusual formats may stay `info`. Add a pattern to
  `toolRules` (`classify.go`) and a row to `classify_test.go`.
* GNTP supports only `NONE` (no password/encryption) and trusted local/LAN Growl servers.
* Terminal width is read once at start (`COLUMNS` or `stty size`).
* Failure detection comes from the log only; Docker's real exit code is not visible through a pipe. Use
  `set -o pipefail; docker build . 2>&1 | dbuildi`.


## 👤 Author
        
[Hadi Cahyadi](mailto:cumulus13@gmail.com)
    

[![Buy Me a Coffee](https://www.buymeacoffee.com/assets/img/custom_images/orange_img.png)](https://www.buymeacoffee.com/cumulus13)

[![Donate via Ko-fi](https://ko-fi.com/img/githubbutton_sm.svg)](https://ko-fi.com/cumulus13)
 
[Support me on Patreon](https://www.patreon.com/cumulus13)