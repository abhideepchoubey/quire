# Quire

A PDF editor for Mac, Windows and Linux: https://quire.abhideep.shop

Mark up, sign, fill in, edit, lock and convert PDFs. Documents never leave your computer.

![Quire with a marked-up contract](packaging/screenshot.png)

## Install

**Mac** (macOS 13 or later, Apple silicon and Intel) and **Linux** (64-bit Intel/AMD or ARM, glibc based):

```bash
curl -fsSL https://github.com/abhideepchoubey/quire-website/releases/latest/download/install.sh | sh
```

**Windows** 10 or 11, in PowerShell:

```powershell
irm https://github.com/abhideepchoubey/quire-website/releases/latest/download/install.ps1 | iex
```

Or download the app and open it: [Quire.dmg](https://github.com/abhideepchoubey/quire-website/releases/latest/download/Quire.dmg) for Mac, [Quire-Setup.exe](https://github.com/abhideepchoubey/quire-website/releases/latest/download/Quire-Setup.exe) for Windows, [quire-linux-amd64.deb](https://github.com/abhideepchoubey/quire-website/releases/latest/download/quire-linux-amd64.deb) for Ubuntu, Debian and Mint, or [quire-linux-amd64.rpm](https://github.com/abhideepchoubey/quire-website/releases/latest/download/quire-linux-amd64.rpm) for Fedora. Quire is not signed with a paid Apple or Microsoft certificate, so the first time the system warns you:

- Mac: close the message, then choose Open Anyway in System Settings, Privacy & Security.
- Windows: choose More info, then Run anyway. Where Smart App Control is on, Windows 11 blocks Quire with no such choice, because it is not signed yet.

Only the `.deb` and `.rpm` ask for your password, and they bring everything they need. After the one-line install on Linux, these packages add more:

| For | Debian, Ubuntu | Without it |
| --- | --- | --- |
| Native window | `libwebkit2gtk-4.1-0` (usually present) | Opens in a browser window |
| Printing | `cups-client` | No printing |

Text recognition uses Tesseract on every system: `brew install tesseract`, `winget install UB-Mannheim.TesseractOCR` or `sudo apt install tesseract-ocr`.

Uninstall on Windows from Settings, Apps, and a `.deb` or `.rpm` like any other package (`sudo apt remove quire`). After the one-line install:

```bash
curl -fsSL https://github.com/abhideepchoubey/quire-website/releases/latest/download/install.sh | sh -s -- --uninstall
```

## What it does

- **Comment**: highlight, underline, strike through, squiggle, pen, pencil, marker, eraser, text, notes, stamps, shapes, arrows
- **Present**: show pages full screen with F11
- **Edit**: change text and pictures on the page, add text, pictures and links, crop, watermark, page and Bates numbers
- **Pages**: reorder, rotate, insert, duplicate, delete, extract, split, combine
- **Forms**: fill in, or add text fields, checkboxes and dropdowns
- **Sign**: drawn, typed or scanned signatures, and certificate signatures with your own or an imported digital ID (.p12, .pfx)
- **Protect**: AES-256 passwords and permissions, unlocking, true redaction, removal of hidden information
- **Shortcuts**: a key for every tool and command, which you can change (press F1)
- **Convert**: export to Word, PNG, JPEG or text, recognise text in scans, shrink, flatten

## Limits

- Page text is edited line by line; paragraphs do not reflow. Edited lines are set in Liberation Sans, Serif or Mono, so other typefaces change slightly.
- Word export keeps text and basic styling, not layout or pictures.
- A digital ID made in Quire is self-issued. Other people's readers show it as unverified until they trust it. For automatic trust, import an ID from a certificate authority.

## Development

Go for the engine, server and window; plain HTML, CSS and JavaScript in `web/` for the interface, embedded in the binary. PDFium runs as WebAssembly, so no C compiler is needed.

```bash
go run ./cmd/quire file.pdf
```

```bash
go test ./...
```

```bash
packaging/build.sh
```

The Mac packages come from `packaging/mac/build.sh`, which runs on a Mac. GitHub builds and tries out the packages for all three systems on every push to `main`.

To publish a new version, change `VERSION`, push `main`, wait for the build to pass, then run:

```bash
packaging/publish.sh
```

It sends the packages to the website repository, which makes a release of them. This repository can therefore be private while the downloads stay public.

MIT licensed. See `THIRD_PARTY_LICENSES` for the components inside.
