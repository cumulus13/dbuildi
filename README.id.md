# dbuildi

🌐 [English](README.md) · **Bahasa Indonesia**

Parser log `docker build` / `docker buildx build` dengan **progress bar live**, **warna per severity**,
**notifikasi Growl (GNTP)**, dan **exit code non-zero** bila build benar-benar gagal.

Ini adalah port dari `dbuildi.py` (Python + rich + gntplib) ke **Go**: satu binary statis, **hanya standard
library**, dengan klasifikasi log yang jauh lebih cerdas.

```bash
docker build . 2>&1 | dbuildi
docker buildx build --progress=plain . 2>&1 | dbuildi --log build.log -s
```

> Selalu pakai `2>&1`: docker menulis progres BuildKit ke **stderr**.

## Mengapa lebih pintar dari versi Python

Versi Python memakai pencarian substring: baris apa pun yang memuat `error`, `debug`, `warn`, `step`, dst.
langsung diberi level itu. Akibatnya nama paket, modul, dan flag CLI ikut diwarnai sebagai error/debug/warning:

| Baris                                      | Python (lama) | Go (baru) |
|--------------------------------------------|---------------|-----------|
| `Unpacking libwarning-perl ...`            | warning       | info      |
| `Setting up python3-debug ...`             | debug         | info      |
| `Collecting error-handler==1.0`            | error         | info      |
| `ENV DEBUG=1`, `--log-level=debug`         | debug         | info      |
| `Found 0 errors`                           | error         | info      |
| `exit code: 0`                             | error         | info      |
| `npm ERR! code E404`                       | error         | error     |
| `src/a.c:12:5: warning: unused variable`   | warning       | warning   |
| `ModuleNotFoundError: No module named 'x'` | info          | error     |

Cara kerjanya:

1. **Pemisahan prefix BuildKit.** `#5 0.345 teks` dipecah menjadi *hash step* + *timestamp* + *payload*.
   Hanya payload yang diklasifikasi; `#5` dan `0.345` tidak pernah dianggap konten.
2. **Batas kata sadar-identifier.** Keyword level hanya dianggap level jika *tidak menempel* pada
   karakter identifier (`A-Za-z0-9_ - . / \`). `liberror-perl`, `python3-debug`, `error_handler`,
   `golang.org/x/errors` tidak pernah cocok.
3. **Posisi level.** Keyword ber-delimiter (`ERROR:`, `[warn]`, `(DEBUG)`) hanya dihitung bila muncul di
   awal baris (≤ 48 karakter). Kata HURUF BESAR berdiri sendiri (`DEBUG`, `FAILED`) harus dibatasi
   spasi/kurung, jadi `DEBUG=1` tidak cocok.
4. **Pola spesifik tool:** `npm ERR!/WARN`, apt `E:/W:/Err:`, gcc/clang `file:line:col: error`, kompilasi
   Go, Rust `error[E0xxx]`, Python `Traceback` / `XxxError:` / `XxxWarning:`, `curl: (N)`,
   `command not found`, `No such file or directory`, `Permission denied`, dst.
5. **Log terstruktur:** `level=debug`, `{"level":"warn"}`, `severity=error`.
6. **Pengecualian ringkasan:** `0 errors`, `no warnings`, `errors: 0` → info.
7. **Baris "bising" package manager** (`Get:`, `Unpacking`, `Setting up`, `Collecting`, `Downloading`, ...)
   dipaksa info agar nama paket tak pernah memicu warna.
8. **Kegagalan build = pesan docker, bukan sembarang teks.** `failed to solve`, `did not complete
   successfully`, `returned a non-zero code: N` hanya dianggap *fatal* bila berasal dari docker sendiri
   (baris tanpa timestamp output RUN). Program di dalam `RUN` yang mencetak "failed to solve" tidak
   menggagalkan build.
9. **Exit code** didasarkan pada kegagalan fatal tersebut, bukan jumlah baris yang memuat kata "error"
   (banyak build sukses mencetak "error" di log). Gunakan `--strict` untuk perilaku lama.
10. **Konteks blok error.** Output milik step yang gagal dan blok `------ > [2/3] RUN ...:` beserta
    cuplikan Dockerfile diberi warna tersendiri (`errctx`) supaya terlihat satu kelompok, tanpa menambah
    hitungan error.
11. **Progres multi-stage.** `[builder 1/4]` + `[stage-1 1/3]` dihitung sebagai 7 langkah total (versi lama
    melompat antara 4 dan 3). Prefix tiap baris memakai step milik hash-nya (`[builder 2/4]`), bukan step
    terakhir global.

## Fitur yang dipertahankan

* Input dari stdin; format: classic (`Step 1/5 :`), BuildKit plain (`#4 [2/5] RUN`), BuildKit pretty
  (`=> [2/8]`, `=> CACHED`, `=> ERROR`).
* ANSI di-strip sebelum matching; segmen `\r` (progres TTY docker) diproses terpisah.
* Progress bar live (spinner, deskripsi, bar, waktu berjalan) yang hilang saat selesai (transient).
* Warna identik dengan versi rich (tabel di bawah).
* Timestamp `[YYYY/MM/DD HH:MM:SS.mmm]` magenta, label step cyan.
* Growl/GNTP: app `Docker STDIN`, event `error failed warning warn debug success cached step progress info`,
  judul `[LEVEL] Docker STDIN`, ikon `dbuildi.png`, opsi sticky.
* `--log FILE`, `--debug`, `--no-growl`, `-s/--sticky`.
* Exit code `1` bila gagal, `0` bila sukses, `130` bila Ctrl+C.

### Warna

| Level      | Gaya                          |
|------------|-------------------------------|
| error      | putih di merah, berkedip      |
| failed     | merah di kuning               |
| warning    | hitam di `#FFFF00`            |
| debug      | hitam di `#FFAA00`            |
| success    | hitam di `#AAFF00`            |
| cached     | hitam di `#55AA00`            |
| step       | putih di biru                 |
| progress   | biru tebal                    |
| info       | `#00FFFF`                     |
| errctx     | `#FF5555` (baru)              |

Butuh terminal truecolor (24-bit). Warna otomatis mati bila stdout bukan TTY atau `NO_COLOR` di-set.

## Perubahan perilaku yang disengaja

* Header step dicetak sekali per step (gaya `step`). Versi Python hanya memperbarui bar, sehingga baris
  `ERROR [..]` tidak pernah terlihat.
* Growl: pesan identik dalam 2 detik dibuang; pengiriman asinkron dan tidak memblokir stream. Default
  `--notify` sama dengan versi Python (`warning,error,failed,debug,success,progress`); ubah jika `debug`
  terlalu berisik.
* Baris error-level yang tidak fatal tidak lagi menggagalkan build (kecuali `--strict`).

## Instalasi

### Dari release (disarankan)

Unduh arsip untuk platform Anda dari halaman [Releases](../../releases) (linux / macOS / windows,
amd64 + arm64), verifikasi dengan `SHA256SUMS`, lalu taruh `dbuildi` di `PATH`:

```bash
sha256sum -c --ignore-missing SHA256SUMS
tar -xzf dbuildi_vX.Y.Z_linux_amd64.tar.gz
sudo install dbuildi_vX.Y.Z_linux_amd64/dbuildi /usr/local/bin/
```

### Dari source

Butuh Go ≥ 1.21.

```bash
make build      # menghasilkan ./dbuildi
make test       # go vet + unit test
make install    # go install
make dist       # cross-compile + arsip + SHA256SUMS ke dist/
make demo       # jalankan pada testdata/*.log
```

Letakkan `dbuildi.png` di samping binary (atau pakai `--icon`) bila ingin ikon pada notifikasi.

## Opsi

| Opsi                  | Keterangan                                                            |
|-----------------------|-----------------------------------------------------------------------|
| `-s`, `--sticky`      | Notifikasi sticky                                                     |
| `--no-growl`          | Matikan Growl/GNTP                                                    |
| `--growl-host HOST`   | Host Growl (default `127.0.0.1`)                                      |
| `--growl-port PORT`   | Port GNTP (default `23053`)                                           |
| `--icon FILE`         | Ikon PNG                                                              |
| `--notify LIST`       | Level yang dikirim ke Growl, pisah koma                               |
| `--log FILE`          | Tambahkan log mentah ke FILE                                          |
| `--debug`             | Cetak tiap baris mentah (`%q`)                                        |
| `--strict`            | Build gagal bila ada baris level error apa pun                        |
| `--no-color`          | Tanpa warna                                                           |
| `--no-progress`       | Tanpa progress bar                                                    |
| `--version`           | Tampilkan versi                                                       |

## CI/CD (GitHub Actions)

Workflow ada di `.github/workflows/`:

| File          | Pemicu                           | Fungsi                                                                                         |
|---------------|----------------------------------|------------------------------------------------------------------------------------------------|
| `ci.yml`      | push ke main/master, PR, manual  | `gofmt` + `go vet`; tes di Ubuntu, Windows, macOS (`macos-latest` + `macos-15`) dan Go `oldstable`; smoke test binary dengan `testdata/`; cross-compile 6 target dan unggah sebagai artifact |
| `release.yml` | tag `v*`, manual (dry run)       | tes, build arsip lewat `scripts/dist.sh`, publikasi GitHub Release dengan release notes otomatis dan `SHA256SUMS` |
| `dependabot.yml` | mingguan / bulanan            | menjaga versi action dan modul Go tetap terbaru                                                |

Catatan:

* **Tanpa `macos-13` / `macos-14`.** `macos-13` sudah pensiun dan `macos-14` pensiun 2 Nov 2026. CI memakai
  `macos-latest` (saat ini `macos-26`, arm64) dan `macos-15`. Binary macOS Intel di-cross-compile di Linux
  (`GOOS=darwin GOARCH=amd64`), bukan di runner Intel, sehingga tidak butuh image yang sudah pensiun.
* Action yang dipakai: `actions/checkout@v7`, `actions/setup-go@v7`, `actions/upload-artifact@v7`. Release
  memakai `gh` CLI bawaan runner, bukan action pihak ketiga. Dependabot akan membuat PR untuk major baru;
  untuk keamanan supply-chain yang lebih ketat Anda bisa mem-pin tiap action ke commit SHA.
* Token job default hanya-baca; hanya job release yang mendapat `contents: write`.

### Membuat release

```bash
git tag v1.0.0
git push origin v1.0.0
```

Tag yang mengandung tanda hubung (mis. `v1.1.0-rc1`) dipublikasikan sebagai pre-release. Jalankan
`release.yml` secara manual (*Actions → Release → Run workflow*) untuk dry run yang hanya mengunggah hasil
build sebagai artifact.

## Struktur project

```
main.go             CLI, loop stdin, state build, exit code
classify.go         klasifikasi cerdas + parser prefix BuildKit
steps.go            regex step, tracker progres multi-stage, strip ANSI
ui.go               warna, progress bar live
growl.go            klien GNTP/1.0 minimal (REGISTER/NOTIFY, ikon biner)
classify_test.go    tabel test: klasifikasi, step, tracker
testdata/           contoh log sukses dan gagal
scripts/dist.sh     cross-compile + arsip + checksum
.github/            CI, release, dependabot
```

## Keterbatasan

* Klasifikasi berbasis heuristik; output tool dengan format tidak umum bisa tetap `info`. Tambahkan pola di
  `toolRules` (`classify.go`) dan satu baris di `classify_test.go`.
* GNTP hanya mendukung `NONE` (tanpa password/enkripsi) dan Growl lokal/LAN tepercaya.
* Lebar terminal dibaca sekali saat start (`COLUMNS` atau `stty size`).
* Deteksi kegagalan hanya dari log; exit code docker asli tidak terlihat lewat pipe. Gunakan
  `set -o pipefail; docker build . 2>&1 | dbuildi`.

## 👤 Author
        
[Hadi Cahyadi](mailto:cumulus13@gmail.com)
    

[![Buy Me a Coffee](https://www.buymeacoffee.com/assets/img/custom_images/orange_img.png)](https://www.buymeacoffee.com/cumulus13)

[![Donate via Ko-fi](https://ko-fi.com/img/githubbutton_sm.svg)](https://ko-fi.com/cumulus13)
 
[Support me on Patreon](https://www.patreon.com/cumulus13)